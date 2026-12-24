package appvpn

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Routing: a "uidrange" rule per selected app sends its sockets to appsTable
// (tunnel default route, "throw" routes for local networks, which hand the
// lookup back to Tailscale's and the main table). The apps' DNS (port 53),
// whatever the resolver, goes to dnsTable (tunnel only); dnsMark keeps it
// there if the kernel reroutes after the DNS rewrite. With the
// kill switch, both tables end with an "unreachable" default route: without a
// tunnel, the lookup stops there instead of going on to the main table.
//
// A rule leads what bears the tunnel's address to dnsTable too: the kernel's
// answers for a closed connection are sent by root, not by the app. No "throw"
// there: this address means nothing on the local networks.
//
// With the kill switch, rules refuse what must not leave at all: port 853 to
// the local networks (reached only after their "throw" routes), and all the
// IPv6 of the apps, which the tunnel does not carry, but for the local prefixes.
// These rules refuse by themselves, not through a route: an "unreachable" IPv6
// route is not seen by a socket bound to an interface. They also hold for a
// socket that its app has closed, whose last packets have no owner any more for
// ip6tables. Their table is only a mark to recognise and remove them.
const (
	appsTable   = "5180"
	dnsTable    = "5181"
	blockTable6 = "5182" // IPv6 only; up to 0.4.0-2 it had routes
	appsPrio    = "5100"
	dnsPrio     = "5099" // before Tailscale's rules (5210 and up)
	sourcePrio  = "5098"
	refusePrio  = "5101"
	endPrio     = "5102" // where the local IPv6 goes on, past refusePrio
	dnsMark     = "0x5c0/0xfff"
	// barrierMetric puts the unreachable route behind the tunnel's (metric 0).
	barrierMetric = "4278198272"
	// probeMark is set by App VPN's own public IP check: it may use the
	// tunnel (table dnsTable) though root is not a selected app.
	probeMark    = 0x5c2
	probeMarkStr = "0x5c2/0xfff"
)

// localNetworks never go through the tunnel: home network, Docker,
// Tailscale, link-local.
var localNetworks = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"}

// isPublic reports whether an address can be reached without the tunnel.
func isPublic(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !slices.ContainsFunc(localNetworks, func(n string) bool {
		return netip.MustParsePrefix(n).Contains(a)
	})
}

// applyRouting sets the routes, then brings the rules to the wanted ones by
// difference: the rules of an app that stays selected are never removed.
func applyRouting(fr firewallRules) error {
	var b batch
	for _, n := range localNetworks {
		b.run("ip", "route", "replace", "throw", n, "table", appsTable)
	}
	for _, table := range []string{appsTable, dnsTable} {
		if fr.killSwitch {
			b.run("ip", "route", "replace", "unreachable", "default", "metric", barrierMetric, "table", table)
		} else {
			removeBarrier(table)
		}
	}
	b.add(updateRules(ipv4, wantedRules(fr), func(r ipRule) bool { return fr.keepAddress && r.from != "" }))
	return b.err()
}

// applyRouting6 sets or removes the IPv6 barrier.
func applyRouting6(fr firewallRules) error {
	if !fr.killSwitch {
		return removeRouting6()
	}
	if err := updateRules(ipv6, wantedRules6(fr), nil); err != nil {
		return err
	}
	remove("ip", ipv6, "route", "flush", "table", blockTable6) // of an older version
	return nil
}

func removeRouting6() error {
	err := updateRules(ipv6, nil, nil)
	remove("ip", ipv6, "route", "flush", "table", blockTable6)
	return err
}

// removeRouting deletes our IPv4 rules and routes, and nothing else.
func removeRouting() error {
	err := updateRules(ipv4, nil, nil)
	for _, n := range localNetworks {
		remove("ip", "route", "del", "throw", n, "table", appsTable)
	}
	removeBarrier(appsTable)
	removeBarrier(dnsTable)
	return err
}

func removeBarrier(table string) {
	remove("ip", "route", "del", "unreachable", "default", "metric", barrierMetric, "table", table)
}

// updateSourceRule sets the rule of the tunnel's address, or removes it (invalid
// address), and leaves the others as they are.
func updateSourceRule(addr netip.Addr) error {
	return updateRules(ipv4, sourceRules(addr), func(r ipRule) bool { return r.from == "" })
}

// updateRules adds the missing rules of a family, then deletes our stale ones,
// but for those to keep (nil: none).
func updateRules(family string, want []ipRule, keep func(ipRule) bool) error {
	out, err := output("", "ip", family, "rule", "show")
	if err != nil {
		return err
	}
	var b batch
	have := parseRules(family, out)
	if keep != nil {
		have = slices.DeleteFunc(have, keep)
	}
	add, del := diffRules(have, want)
	for _, r := range add {
		b.run("ip", r.args("add")...)
	}
	if len(b.errs) > 0 {
		return b.err() // the old rules may be all that protects the apps
	}
	for _, r := range del {
		b.run("ip", r.args("del")...)
	}
	return b.err()
}

// Families, as options of ip.
const (
	ipv4 = "-4"
	ipv6 = "-6"
)

// ipRule is an "ip rule" in one of the forms App VPN adds. Empty: not set.
type ipRule struct{ family, prio, from, to, fwmark, uidrange, proto, dport, table, action string }

func (r ipRule) args(action string) []string {
	args := []string{r.family, "rule", action, "priority", r.prio}
	for _, f := range [][2]string{{"from", r.from}, {"to", r.to}, {"fwmark", r.fwmark}, {"uidrange", r.uidrange}, {"ipproto", r.proto}, {"dport", r.dport}} {
		if f[1] != "" {
			args = append(args, f[0], f[1])
		}
	}
	args = append(args, "lookup", r.table)
	if r.action == "" && action == "del" {
		// The kernel deletes the first rule that has all that is given: without the
		// type (a plain lookup), it may be one with an address and an action.
		return append(args, "type", "unicast")
	}
	return append(args, strings.Fields(r.action)...)
}

func sourceRules(addr netip.Addr) []ipRule {
	if !addr.IsValid() {
		return nil
	}
	return []ipRule{{family: ipv4, prio: sourcePrio, from: addr.String(), table: dnsTable}}
}

func wantedRules(fr firewallRules) []ipRule {
	rules := append(sourceRules(fr.source),
		ipRule{family: ipv4, prio: dnsPrio, fwmark: dnsMark, table: dnsTable},
		ipRule{family: ipv4, prio: dnsPrio, fwmark: probeMarkStr, table: dnsTable})
	for _, uid := range uniqueUIDs(fr.uids) {
		r := strconv.Itoa(uid) + "-" + strconv.Itoa(uid)
		for _, proto := range protocols {
			rules = append(rules, ipRule{family: ipv4, prio: dnsPrio, uidrange: r, proto: proto, dport: "53", table: dnsTable})
		}
		rules = append(rules, ipRule{family: ipv4, prio: appsPrio, uidrange: r, table: appsTable})
		if fr.killSwitch {
			for _, proto := range protocols {
				rules = append(rules, ipRule{family: ipv4, prio: refusePrio, uidrange: r, proto: proto, dport: "853", table: appsTable, action: unreachable})
			}
		}
	}
	return rules
}

// Actions of a rule. None: the lookup in its table.
const (
	unreachable = "unreachable"
	nop         = "nop"
)

// wantedRules6 returns the rules in the order to add them: what lets the local
// IPv6 through first. If a "goto" loses its target, the kernel skips it and the
// app is blocked.
func wantedRules6(fr firewallRules) []ipRule {
	rules := []ipRule{{family: ipv6, prio: endPrio, table: blockTable6, action: nop}}
	for _, uid := range uniqueUIDs(fr.uids) {
		app := ipRule{family: ipv6, uidrange: strconv.Itoa(uid) + "-" + strconv.Itoa(uid), table: blockTable6}
		for _, n := range slices.Concat(localNetworks6, fr.prefixes6) {
			local := app
			local.prio, local.to, local.action = appsPrio, n, "goto "+endPrio
			rules = append(rules, local)
		}
		app.action = unreachable
		for _, proto := range protocols {
			for _, port := range []string{"53", "853"} { // even to the home router
				dns := app
				dns.prio, dns.proto, dns.dport = dnsPrio, proto, port
				rules = append(rules, dns)
			}
		}
		app.prio = refusePrio
		rules = append(rules, app)
	}
	return rules
}

// parseRules returns our rules among the output of "ip rule show" for a
// family, such as
//
//	5099:	from all uidrange 1001-1001 ipproto udp dport 53 lookup 5181
//
// A rule with any other field, priority or table belongs to other software.
func parseRules(family, out string) []ipRule {
	var rules []ipRule
	for _, line := range strings.Split(out, "\n") {
		if r, err := parseRule(family, line); err == nil {
			rules = append(rules, r)
		}
	}
	return rules
}

func parseRule(family, line string) (ipRule, error) {
	prio, rest, _ := strings.Cut(line, ":")
	r := ipRule{family: family, prio: strings.TrimSpace(prio)}
	notOurs := fmt.Errorf("not our rule: %q", line)
	for f := strings.Fields(rest); len(f) > 0; {
		key := f[0]
		f = f[1:]
		switch key {
		case unreachable, nop:
			r.action = key
			continue
		case "[unresolved]": // a "goto" whose target is gone
			continue
		}
		if len(f) == 0 {
			return r, notOurs
		}
		value := f[0]
		f = f[1:]
		switch key {
		case "from":
			if value != "all" {
				r.from = value
			}
		case "to":
			r.to = value
		case "fwmark":
			r.fwmark = value
		case "uidrange":
			r.uidrange = value
		case "ipproto":
			r.proto = protoName(value)
		case "dport":
			r.dport = value
		case "lookup":
			r.table = value
		case "goto":
			r.action = "goto " + value
		default:
			return r, notOurs
		}
	}
	if !slices.Contains(ruleShapes(), r.shape()) {
		return r, notOurs
	}
	return r, nil
}

// shape is the rule without what changes: its app and its addresses.
func (r ipRule) shape() ipRule {
	for _, s := range []*string{&r.from, &r.to, &r.uidrange} {
		if *s != "" {
			*s = "any"
		}
	}
	return r
}

// ruleShapes returns the shape of every rule that this version or an older one
// adds.
func ruleShapes() []ipRule {
	all := firewallRules{uids: []int{1}, killSwitch: true, source: netip.AddrFrom4([4]byte{10, 5, 0, 2})}
	shapes := append(wantedRules(all), wantedRules6(all)...)
	shapes = append(shapes, ipRule{family: ipv6, prio: appsPrio, uidrange: "1-1", table: blockTable6}) // up to 0.4.0-2
	for i, r := range shapes {
		shapes[i] = r.shape()
	}
	return shapes
}

// currentRuleUIDs returns the users of the rules in place.
func currentRuleUIDs() ([]int, error) {
	out, err := output("", "ip", ipv4, "rule", "show")
	return ruleUIDs(out), err
}

// ruleUIDs returns the users that "ip -4 rule show" sends to appsTable.
func ruleUIDs(out string) []int {
	var uids []int
	for _, r := range parseRules(ipv4, out) {
		first, last, _ := strings.Cut(r.uidrange, "-")
		if uid, err := strconv.Atoi(first); err == nil && uid != 0 && first == last && r.table == appsTable {
			uids = append(uids, uid)
		}
	}
	return uniqueUIDs(uids)
}

// protoName: ip prints a number when the system has no /etc/protocols.
func protoName(s string) string {
	switch strings.TrimPrefix(s, "ipproto-") {
	case "17":
		return "udp"
	case "6":
		return "tcp"
	}
	return s
}

// diffRules compares our current rules with the wanted ones. A rule present
// twice is deleted once.
func diffRules(have, want []ipRule) (add, del []ipRule) {
	del = slices.Clone(have)
	for _, r := range want {
		if i := slices.Index(del, r); i >= 0 {
			del = slices.Delete(del, i, i+1)
		} else {
			add = append(add, r)
		}
	}
	return add, del
}
