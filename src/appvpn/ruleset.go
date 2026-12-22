package appvpn

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// Firewall chains, all named APPVPN_*:
//   - APPVPN_KILL: kill switch, the apps reach only lo, the tunnel and local
//     networks, and DNS only through the tunnel; the tunnel's encrypted packets
//     are let out.
//   - APPVPN_ONLY, APPVPN_FWD: the tunnel is reserved to the selected apps
//     (and to App VPN's own IP check, marked probeMark).
//   - APPVPN_IN: from the tunnel, only the answers to the apps come in (and
//     APPVPN_FWD forwards nothing). RETURN: the NAS's own firewall still applies.
//   - APPVPN_MARK, APPVPN_DNS: the apps' DNS goes to the provider's resolver,
//     including what they send to a local stub (127.0.0.53, dnsmasq), which
//     would ask over the home connection.
//   - APPVPN_POST: last check with the kill switch, rewritten DNS leaves only
//     by the tunnel. The OUTPUT chains see the interface chosen before the
//     rewrite (lo for a local stub), only POSTROUTING sees the real one.
//   - APPVPN_NAT: source NAT on the tunnel.
//   - APPVPN_KILL6: IPv6 block, local prefixes allowed. Always on with the
//     kill switch: the tunnel is IPv4 only.
type firewallChain struct{ cmd, table, parent, name string }

// chains is ordered by table, the filter table first: iptables-restore
// commits one table at a time, and the kill switch must be the first in place.
var chains = []firewallChain{
	{"iptables", "filter", "OUTPUT", "APPVPN_KILL"},
	{"iptables", "filter", "OUTPUT", "APPVPN_ONLY"},
	{"iptables", "filter", "INPUT", "APPVPN_IN"},
	{"iptables", "filter", "FORWARD", "APPVPN_FWD"},
	{"iptables", "mangle", "OUTPUT", "APPVPN_MARK"},
	{"iptables", "mangle", "POSTROUTING", "APPVPN_POST"},
	{"iptables", "nat", "OUTPUT", "APPVPN_DNS"},
	{"iptables", "nat", "POSTROUTING", "APPVPN_NAT"},
	{"ip6tables", "filter", "OUTPUT", "APPVPN_KILL6"},
}

var protocols = []string{"udp", "tcp"}

var localNetworks6 = []string{"fe80::/10", "fc00::/7"}

type firewallRules struct {
	uids       []int
	dns        netip.Addr // the provider's resolver; invalid: tunnel down
	killSwitch bool
	blockIPv6  bool

	// Set by applyRules and applyFirewall.
	tunnel        string   // tunnel interface
	encryptedMark string   // mark of the tunnel's own packets
	prefixes6     []string // the home network's global IPv6 prefixes
}

// ruleset returns the iptables-restore input (cmd "iptables" or "ip6tables")
// that replaces the content of our chains. Declaring a chain empties it in the
// same transaction, so each table goes from the old rules to the new ones at
// once. Nothing outside our chains is touched.
func (fr firewallRules) ruleset(cmd string) string {
	rules := fr.chainRules()
	var b strings.Builder
	for i, c := range chains {
		if c.cmd != cmd || (i > 0 && chains[i-1].cmd == cmd && chains[i-1].table == c.table) {
			continue
		}
		var names []string
		for _, o := range chains {
			if o.cmd == cmd && o.table == c.table {
				names = append(names, o.name)
			}
		}
		fmt.Fprintf(&b, "*%s\n", c.table)
		for _, name := range names {
			fmt.Fprintf(&b, ":%s - [0:0]\n", name)
		}
		for _, name := range names {
			for _, r := range rules[name] {
				fmt.Fprintf(&b, "-A %s %s\n", name, r)
			}
		}
		b.WriteString("COMMIT\n")
	}
	return b.String()
}

// chainRules returns the rules of each chain, in order.
func (fr firewallRules) chainRules() map[string][]string {
	rules := map[string][]string{}
	add := func(chain, format string, args ...any) {
		rules[chain] = append(rules[chain], fmt.Sprintf(format, args...))
	}

	// rejectDNS goes before the local networks: neither the home router's
	// resolver, nor a provider's private one (10.2.0.1) looked for on the LAN.
	rejectDNS := func(chain, app, out string) {
		for _, proto := range protocols {
			for _, port := range []int{53, 853} {
				add(chain, "%s %s-p %s --dport %d -j REJECT", app, out, proto, port)
			}
		}
	}

	add("APPVPN_KILL", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	// These two first: a VPN server may listen on port 53.
	add("APPVPN_MARK", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	add("APPVPN_DNS", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	add("APPVPN_ONLY", "! -o %s -j RETURN", fr.tunnel)
	add("APPVPN_ONLY", "-m mark --mark %s -j RETURN", probeMarkStr)
	add("APPVPN_IN", "! -i %s -j RETURN", fr.tunnel)
	add("APPVPN_IN", "-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN")
	add("APPVPN_IN", "-j DROP")
	add("APPVPN_FWD", "-i %s -j DROP", fr.tunnel)
	add("APPVPN_FWD", "-o %s -j REJECT", fr.tunnel)
	add("APPVPN_NAT", "-o %s -j MASQUERADE", fr.tunnel)

	if fr.killSwitch {
		add("APPVPN_POST", "! -o %s -m mark --mark %s -j DROP", fr.tunnel, dnsMark)
	}

	for _, uid := range uniqueUIDs(fr.uids) {
		app := fmt.Sprintf("-m owner --uid-owner %d", uid)
		if dns := fr.resolver(); dns.IsValid() {
			for _, proto := range protocols {
				add("APPVPN_MARK", "%s -p %s --dport 53 -j MARK --set-xmark %s", app, proto, dnsMark)
				add("APPVPN_DNS", "%s -p %s --dport 53 -j DNAT --to-destination %s", app, proto, dns)
			}
		}
		add("APPVPN_ONLY", "%s -j RETURN", app)
		if fr.killSwitch {
			// Asked to a local stub, rewritten; APPVPN_POST checks where it goes.
			add("APPVPN_KILL", "%s -o lo -d %s -m mark --mark %s -j RETURN", app, fr.resolver(), dnsMark)
			rejectDNS("APPVPN_KILL", app, "! -o "+fr.tunnel+" ")
			add("APPVPN_KILL", "%s -o lo -j RETURN", app)
			add("APPVPN_KILL", "%s -o %s -j RETURN", app, fr.tunnel)
			for _, n := range localNetworks {
				add("APPVPN_KILL", "%s -d %s -j RETURN", app, n)
			}
			add("APPVPN_KILL", "%s -j REJECT", app)
		}
		if fr.killSwitch || fr.blockIPv6 {
			if fr.killSwitch || fr.dns.IsValid() { // the tunnel carries no IPv6
				rejectDNS("APPVPN_KILL6", app, "")
			}
			add("APPVPN_KILL6", "%s -o lo -j RETURN", app)
			for _, n := range slices.Concat(localNetworks6, fr.prefixes6) {
				add("APPVPN_KILL6", "%s -d %s -j RETURN", app, n)
			}
			add("APPVPN_KILL6", "%s -j REJECT", app)
		}
	}
	add("APPVPN_ONLY", "-j REJECT")
	return rules
}

// resolver returns where the apps' DNS is sent. Tunnel down: with the kill
// switch, the queries must still not reach the home resolver (they are
// rewritten, then blocked); without it, the apps use the home connection as if
// App VPN was not there (invalid address: no rewrite).
func (fr firewallRules) resolver() netip.Addr {
	if !fr.dns.IsValid() && fr.killSwitch {
		return netip.MustParseAddr(nordDNS)
	}
	return fr.dns
}

// uniqueUIDs sorts the UIDs and drops duplicates: two apps may share a user.
func uniqueUIDs(uids []int) []int {
	u := slices.Clone(uids)
	slices.Sort(u)
	return slices.Compact(u)
}
