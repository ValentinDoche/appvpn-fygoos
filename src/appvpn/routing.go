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
// IPv6, which the tunnel does not carry: with the kill switch, a rule per app
// leads to blockTable6, "throw" routes for the local prefixes and an
// "unreachable" default. It holds without ip6tables.
const (
	appsTable   = "5180"
	dnsTable    = "5181"
	blockTable6 = "5182" // IPv6 only
	appsPrio    = "5100"
	dnsPrio     = "5099" // before Tailscale's rules (5210 and up)
	sourcePrio  = "5098"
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
	b.add(updateRules(ipv4, wantedRules(fr)))
	return b.err()
}

// applyRouting6 sets or removes the IPv6 barrier. The table is complete before
// the first rule leads to it: local IPv6 is not cut.
func applyRouting6(uids []int, killSwitch bool, prefixes []string) error {
	if !killSwitch {
		return removeRouting6()
	}
	var b batch
	b.run("ip", ipv6, "route", "replace", "unreachable", "default", "metric", barrierMetric, "table", blockTable6)
	local := slices.Concat(localNetworks6, prefixes)
	for _, n := range local {
		b.run("ip", ipv6, "route", "replace", "throw", n, "table", blockTable6)
	}
	out, err := output("", "ip", ipv6, "route", "show", "table", blockTable6)
	b.add(err)
	for _, n := range staleThrows(out, local) { // the home prefix changed
		b.run("ip", ipv6, "route", "del", "throw", n, "table", blockTable6)
	}
	b.add(updateRules(ipv6, wantedRules6(uids)))
	return b.err()
}

// staleThrows returns the "throw" routes shown by "ip -6 route show" that are
// not wanted any more.
func staleThrows(out string, want []string) []string {
	var stale []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 1 && f[0] == "throw" && !slices.Contains(want, f[1]) {
			stale = append(stale, f[1])
		}
	}
	return stale
}

func removeRouting6() error {
	err := updateRules(ipv6, nil)
	remove("ip", ipv6, "route", "flush", "table", blockTable6)
	return err
}

// removeRouting deletes our IPv4 rules and routes, and nothing else.
func removeRouting() error {
	err := updateRules(ipv4, nil)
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
	out, err := output("", "ip", ipv4, "rule", "show")
	if err != nil {
		return err
	}
	others := slices.DeleteFunc(parseRules(ipv4, out), func(r ipRule) bool { return r.from != "" })
	return updateRules(ipv4, append(sourceRules(addr), others...))
}

// updateRules adds the missing rules of a family, then deletes our stale ones.
func updateRules(family string, want []ipRule) error {
	out, err := output("", "ip", family, "rule", "show")
	if err != nil {
		return err
	}
	var b batch
	add, del := diffRules(parseRules(family, out), want)
	for _, r := range add {
		b.run("ip", r.args("add")...)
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
type ipRule struct{ family, prio, from, fwmark, uidrange, proto, dport, table string }

func (r ipRule) args(action string) []string {
	args := []string{r.family, "rule", action, "priority", r.prio}
	for _, f := range [][2]string{{"from", r.from}, {"fwmark", r.fwmark}, {"uidrange", r.uidrange}, {"ipproto", r.proto}, {"dport", r.dport}} {
		if f[1] != "" {
			args = append(args, f[0], f[1])
		}
	}
	return append(args, "lookup", r.table)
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
	}
	return rules
}

func wantedRules6(uids []int) []ipRule {
	var rules []ipRule
	for _, uid := range uniqueUIDs(uids) {
		r := strconv.Itoa(uid) + "-" + strconv.Itoa(uid)
		rules = append(rules, ipRule{family: ipv6, prio: appsPrio, uidrange: r, table: blockTable6})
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
	f := strings.Fields(rest)
	if len(f)%2 != 0 {
		return r, fmt.Errorf("not our rule: %q", line)
	}
	for i := 0; i < len(f); i += 2 {
		switch key, value := f[i], f[i+1]; {
		case key == "from":
			if value != "all" {
				r.from = value
			}
		case key == "fwmark" && (value == dnsMark || value == probeMarkStr):
			r.fwmark = value
		case key == "uidrange":
			r.uidrange = value
		case key == "ipproto":
			r.proto = protoName(value)
		case key == "dport":
			r.dport = value
		case key == "lookup":
			r.table = value
		default:
			return r, fmt.Errorf("not our rule: %q", line)
		}
	}
	dns := family == ipv4 && r.prio == dnsPrio && r.table == dnsTable
	table := appsTable
	if family == ipv6 {
		table = blockTable6
	}
	switch {
	case r.from != "":
		if (r != ipRule{family: ipv4, prio: sourcePrio, from: r.from, table: dnsTable}) {
			return r, fmt.Errorf("not our rule: %q", line)
		}
	case dns && r.fwmark != "" && r.uidrange == "" && r.proto == "" && r.dport == "":
	case dns && r.fwmark == "" && r.uidrange != "" && r.proto != "" && r.dport == "53":
	case r.prio == appsPrio && r.table == table && r.fwmark == "" && r.uidrange != "" && r.proto == "" && r.dport == "":
	default:
		return r, fmt.Errorf("not our rule: %q", line)
	}
	return r, nil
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
