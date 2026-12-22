package appvpn

import (
	"fmt"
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
const (
	appsTable = "5180"
	dnsTable  = "5181"
	appsPrio  = "5100"
	dnsPrio   = "5099" // before Tailscale's rules (5210 and up)
	dnsMark   = "0x5c0/0xfff"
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
func applyRouting(uids []int, killSwitch bool) error {
	var b batch
	for _, n := range localNetworks {
		b.run("ip", "route", "replace", "throw", n, "table", appsTable)
	}
	for _, table := range []string{appsTable, dnsTable} {
		if killSwitch {
			b.run("ip", "route", "replace", "unreachable", "default", "metric", barrierMetric, "table", table)
		} else {
			removeBarrier(table)
		}
	}
	b.add(updateRules(wantedRules(uids)))
	return b.err()
}

// removeRouting deletes our rules and routes, and nothing else.
func removeRouting() error {
	err := updateRules(nil)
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

// updateRules adds the missing rules, then deletes our stale ones.
func updateRules(want []ipRule) error {
	out, err := output("", "ip", "-4", "rule", "show")
	if err != nil {
		return err
	}
	var b batch
	add, del := diffRules(parseRules(out), want)
	for _, r := range add {
		b.run("ip", r.args("add")...)
	}
	for _, r := range del {
		b.run("ip", r.args("del")...)
	}
	return b.err()
}

// ipRule is an "ip rule" in one of the forms App VPN adds. Empty: not set.
type ipRule struct{ prio, fwmark, uidrange, proto, dport, table string }

func (r ipRule) args(action string) []string {
	args := []string{"-4", "rule", action, "priority", r.prio}
	for _, f := range [][2]string{{"fwmark", r.fwmark}, {"uidrange", r.uidrange}, {"ipproto", r.proto}, {"dport", r.dport}} {
		if f[1] != "" {
			args = append(args, f[0], f[1])
		}
	}
	return append(args, "lookup", r.table)
}

func wantedRules(uids []int) []ipRule {
	rules := []ipRule{
		{prio: dnsPrio, fwmark: dnsMark, table: dnsTable},
		{prio: dnsPrio, fwmark: probeMarkStr, table: dnsTable},
	}
	for _, uid := range uniqueUIDs(uids) {
		r := strconv.Itoa(uid) + "-" + strconv.Itoa(uid)
		for _, proto := range protocols {
			rules = append(rules, ipRule{prio: dnsPrio, uidrange: r, proto: proto, dport: "53", table: dnsTable})
		}
		rules = append(rules, ipRule{prio: appsPrio, uidrange: r, table: appsTable})
	}
	return rules
}

// parseRules returns our rules among the output of "ip rule show", such as
//
//	5099:	from all uidrange 1001-1001 ipproto udp dport 53 lookup 5181
//
// A rule with any other field, priority or table belongs to other software.
func parseRules(out string) []ipRule {
	var rules []ipRule
	for _, line := range strings.Split(out, "\n") {
		if r, err := parseRule(line); err == nil {
			rules = append(rules, r)
		}
	}
	return rules
}

func parseRule(line string) (ipRule, error) {
	prio, rest, _ := strings.Cut(line, ":")
	r := ipRule{prio: strings.TrimSpace(prio)}
	f := strings.Fields(rest)
	if len(f)%2 != 0 {
		return r, fmt.Errorf("not our rule: %q", line)
	}
	for i := 0; i < len(f); i += 2 {
		switch key, value := f[i], f[i+1]; {
		case key == "from" && value == "all":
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
	dns := r.prio == dnsPrio && r.table == dnsTable
	switch {
	case dns && r.fwmark != "" && r.uidrange == "" && r.proto == "" && r.dport == "":
	case dns && r.fwmark == "" && r.uidrange != "" && r.proto != "" && r.dport == "53":
	case r.prio == appsPrio && r.table == appsTable && r.fwmark == "" && r.uidrange != "" && r.proto == "" && r.dport == "":
	default:
		return r, fmt.Errorf("not our rule: %q", line)
	}
	return r, nil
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
