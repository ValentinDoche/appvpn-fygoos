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
//   - APPVPN_IN: from the tunnel, only the answers to the apps come in, and what
//     is for the forwarded port while it is open (and APPVPN_FWD forwards
//     nothing). RETURN: the NAS's own firewall still applies.
//   - APPVPN_MARK, APPVPN_DNS: the apps' DNS goes to the provider's resolver,
//     including what they send to a local stub (127.0.0.53, dnsmasq), which
//     would ask over the home connection.
//   - APPVPN_POST: last check with the kill switch, rewritten DNS leaves only
//     by the tunnel. The OUTPUT chains see the interface chosen before the
//     rewrite (lo for a local stub), only POSTROUTING sees the real one.
//   - APPVPN_SRC: what bears the tunnel's address leaves only by the tunnel,
//     whoever sends it, even without the kill switch. The kernel answers for
//     the closed connections of an app (TCP resets, ICMP errors) as no user:
//     only the address tells that they are the app's.
//   - APPVPN_DST: what enters by the tunnel is addressed to it, and is an answer
//     or for the forwarded port, or it is dropped. This comes before any other
//     rule can accept it, and before the source NAT is undone: after it, an answer
//     to an app and a packet that the VPN server forges for a connection between
//     the NAS and the home network look the same, and both are of a known
//     connection. APPVPN_IN says the same once more, after the NAT.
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
	sourceChain,
	destinationChain,
	{"iptables", "nat", "OUTPUT", "APPVPN_DNS"},
	{"iptables", "nat", "POSTROUTING", "APPVPN_NAT"},
	{"ip6tables", "filter", "OUTPUT", "APPVPN_KILL6"},
}

// sourceChain and destinationChain need the tunnel's address: they are also
// loaded alone, before the interface gets it.
var (
	sourceChain      = firewallChain{"iptables", "mangle", "POSTROUTING", "APPVPN_SRC"}
	destinationChain = firewallChain{"iptables", "mangle", "PREROUTING", "APPVPN_DST"}
)

// anyUser matches the packets of every process. Those of the kernel, and of a
// socket that its process has closed, have no user.
const anyUser = "-m owner --uid-owner 0-4294967294"

var protocols = []string{"udp", "tcp"}

var localNetworks6 = []string{"fe80::/10", "fc00::/7"}

type firewallRules struct {
	uids       []int
	dns        netip.Addr // the provider's resolver; invalid: tunnel down
	killSwitch bool
	blockIPv6  bool
	open       openPort // the forwarded port

	// Set by applyRules and applyFirewall.
	address       netip.Addr // the tunnel's address; invalid: no tunnel
	source        netip.Addr // the same; invalid: none to guard, see ownSource
	keepAddress   bool       // the address could not be read: leave what depends on it
	tunnel        string     // tunnel interface
	encryptedMark string     // mark of the tunnel's own packets
	prefixes6     []string   // the home network's global IPv6 prefixes
}

// openPort is the port that enters by the tunnel. The zero value: none.
type openPort struct {
	port     uint16
	tcp, udp bool // a chosen app listens on it
}

func (o openPort) isOpen(proto string) bool {
	return o.port != 0 && (proto == "tcp" && o.tcp || proto == "udp" && o.udp)
}

// incoming are the matches of the packets that may enter by the tunnel for the
// forwarded port, as long as the tunnel's address is ours alone. They follow the
// port that the connection was opened to: one opened by an earlier port ends, and
// the ICMP errors about a connection (path MTU) come in.
func (fr firewallRules) incoming() []string {
	if !fr.address.IsValid() || !fr.source.IsValid() {
		return nil
	}
	var res []string
	for _, proto := range protocols {
		if fr.open.isOpen(proto) {
			res = append(res, fmt.Sprintf("-d %s -m conntrack --ctstate NEW,ESTABLISHED,RELATED --ctdir ORIGINAL --ctproto %s --ctorigdstport %d",
				fr.address, proto, fr.open.port))
		}
	}
	return res
}

// answers matches what comes back for a connection that the NAS opened.
const answers = "-m conntrack --ctstate ESTABLISHED,RELATED --ctdir REPLY"

// chainsOf returns the chains of cmd, "iptables" or "ip6tables".
func chainsOf(cmd string) []firewallChain {
	var res []firewallChain
	for _, c := range chains {
		if c.cmd == cmd {
			res = append(res, c)
		}
	}
	return res
}

// jumpsOf returns our chains of a table by the chain that calls them.
func jumpsOf(cmd, table string) map[string][]string {
	res := map[string][]string{}
	for _, c := range chains {
		if c.cmd == cmd && c.table == table {
			res[c.parent] = append(res[c.parent], c.name)
		}
	}
	return res
}

// jumpMoves returns the lines for iptables-restore that put our jumps, to the
// chains called names, first in parent, in the same order. listing is what
// "iptables -S parent" prints. Empty when no other rule comes before one of ours.
func jumpMoves(parent string, names []string, listing string) string {
	var ours []string
	others, low := false, false
	for line := range strings.SplitSeq(listing, "\n") {
		rule, ok := strings.CutPrefix(line, "-A "+parent+" ")
		if !ok {
			continue // the policy
		}
		if name, ok := strings.CutPrefix(rule, "-j "); ok && slices.Contains(names, name) {
			ours = append(ours, name)
			low = low || others
		} else {
			others = true
		}
	}
	if !low {
		return ""
	}
	var b strings.Builder
	for _, name := range ours {
		fmt.Fprintf(&b, "-D %s -j %s\n", parent, name)
	}
	for i, name := range slices.Backward(ours) {
		if slices.Index(ours, name) == i { // one that was there twice is added once
			fmt.Fprintf(&b, "-I %s -j %s\n", parent, name)
		}
	}
	return b.String()
}

// ruleset returns the iptables-restore input that replaces the content of the
// given chains, all of the same command. Declaring a chain empties it in the
// same transaction, so each table goes from the old rules to the new ones at
// once. Nothing outside our chains is touched.
func (fr firewallRules) ruleset(chains []firewallChain) string {
	rules := fr.chainRules()
	var b strings.Builder
	for i, c := range chains {
		if i > 0 && chains[i-1].table == c.table {
			continue
		}
		var names []string
		for _, o := range chains {
			if o.table == c.table {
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

// ruleLists has the rules of each chain, in order.
type ruleLists map[string][]string

func (l ruleLists) add(chain, format string, args ...any) {
	l[chain] = append(l[chain], fmt.Sprintf(format, args...))
}

// rejectDNS goes before the local networks: neither the home router's resolver,
// nor a provider's private one (10.2.0.1) looked for on the LAN.
func (l ruleLists) rejectDNS(chain, app, out string) {
	for _, proto := range protocols {
		for _, port := range []int{53, 853} {
			l.add(chain, "%s %s-p %s --dport %d -j REJECT", app, out, proto, port)
		}
	}
}

// chainRules returns the rules of each chain, in order. The order of the calls
// counts: several of them add to the same chains.
func (fr firewallRules) chainRules() map[string][]string {
	rules := ruleLists{}
	fr.tunnelRules(rules)
	fr.addressRules(rules)
	if fr.killSwitch {
		rules.add("APPVPN_POST", "! -o %s -m mark --mark %s -j DROP", fr.tunnel, dnsMark)
	}
	for _, uid := range uniqueUIDs(fr.uids) {
		fr.appRules(rules, fmt.Sprintf("-m owner --uid-owner %d", uid))
	}
	// No other user. Without a user: the end of the apps' closed connections, and
	// what the kernel answers for them. Refused, the server would not know that
	// they are closed and would go on sending.
	rules.add("APPVPN_ONLY", "%s -j REJECT", anyUser)
	rules.add("APPVPN_ONLY", "-m conntrack --ctstate ESTABLISHED,RELATED -j RETURN")
	rules.add("APPVPN_ONLY", "-j REJECT")
	return rules
}

// tunnelRules are about the interface, whatever its address and the apps.
func (fr firewallRules) tunnelRules(rules ruleLists) {
	rules.add("APPVPN_KILL", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	// These two first: a VPN server may listen on port 53.
	rules.add("APPVPN_MARK", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	rules.add("APPVPN_DNS", "-m mark --mark %s -j RETURN", fr.encryptedMark)
	rules.add("APPVPN_ONLY", "! -o %s -j RETURN", fr.tunnel)
	rules.add("APPVPN_ONLY", "-m mark --mark %s -j RETURN", probeMarkStr)
	rules.add("APPVPN_IN", "! -i %s -j RETURN", fr.tunnel)
	rules.add("APPVPN_IN", "%s -j RETURN", answers)
	fr.portInRules(rules)
	rules.add("APPVPN_IN", "-j DROP")
	rules.add("APPVPN_FWD", "-i %s -j DROP", fr.tunnel)
	rules.add("APPVPN_FWD", "-o %s -j REJECT", fr.tunnel)
	rules.add("APPVPN_NAT", "-o %s -j MASQUERADE", fr.tunnel)
}

// addressRules are about the tunnel's address: the chains APPVPN_SRC and
// APPVPN_DST.
func (fr firewallRules) addressRules(rules ruleLists) {
	rules.add("APPVPN_SRC", "-o %s -j RETURN", fr.tunnel)
	rules.add("APPVPN_SRC", "-o lo -j RETURN")
	if fr.source.IsValid() {
		rules.add("APPVPN_SRC", "-s %s -j DROP", fr.source)
		// The same after the source NAT, which comes later: the answers of a
		// connection made through a local stub come back to the tunnel's address.
		rules.add("APPVPN_SRC", "-m conntrack --ctrepldst %s -j DROP", fr.source)
	}
	if fr.address.IsValid() {
		rules.add("APPVPN_DST", "! -i %s -j RETURN", fr.tunnel)
		rules.add("APPVPN_DST", "! -d %s -j DROP", fr.address)
		rules.add("APPVPN_DST", "%s -j RETURN", answers)
		fr.portDestinationRules(rules)
		rules.add("APPVPN_DST", "-j DROP")
	}
}

// portInRules let what is for the forwarded port through APPVPN_IN, while it is
// open.
func (fr firewallRules) portInRules(rules ruleLists) {
	in := fr.incoming()
	if len(in) == 0 {
		return
	}
	// The match below knows the port that was asked: another program's NAT may
	// lead it to another one.
	for _, proto := range protocols {
		rules.add("APPVPN_IN", "-p %s ! --dport %d -j DROP", proto, fr.open.port)
	}
	for _, match := range in {
		rules.add("APPVPN_IN", "%s -j RETURN", match)
	}
}

// portDestinationRules do the same through APPVPN_DST.
func (fr firewallRules) portDestinationRules(rules ruleLists) {
	in := fr.incoming()
	if len(in) == 0 {
		return
	}
	// An app would answer these on the home network. After the answers: a
	// provider's resolver has such an address.
	for _, n := range localNetworks {
		rules.add("APPVPN_DST", "-s %s -j DROP", n)
	}
	rules.add("APPVPN_DST", "-p tcp -m conntrack --ctstate NEW ! --syn -j DROP")
	for _, match := range in {
		rules.add("APPVPN_DST", "%s -j RETURN", match)
	}
}

// appRules are about one app: its match by user.
func (fr firewallRules) appRules(rules ruleLists, app string) {
	if dns := fr.resolver(); dns.IsValid() {
		for _, proto := range protocols {
			rules.add("APPVPN_MARK", "%s -p %s --dport 53 -j MARK --set-xmark %s", app, proto, dnsMark)
			rules.add("APPVPN_DNS", "%s -p %s --dport 53 -j DNAT --to-destination %s", app, proto, dns)
		}
	}
	rules.add("APPVPN_ONLY", "%s -j RETURN", app)
	if fr.killSwitch {
		// Asked to a local stub, rewritten; APPVPN_POST checks where it goes.
		rules.add("APPVPN_KILL", "%s -o lo -d %s -m mark --mark %s -j RETURN", app, fr.resolver(), dnsMark)
		rules.rejectDNS("APPVPN_KILL", app, "! -o "+fr.tunnel+" ")
		rules.add("APPVPN_KILL", "%s -o lo -j RETURN", app)
		rules.add("APPVPN_KILL", "%s -o %s -j RETURN", app, fr.tunnel)
		for _, n := range localNetworks {
			rules.add("APPVPN_KILL", "%s -d %s -j RETURN", app, n)
		}
		rules.add("APPVPN_KILL", "%s -j REJECT", app)
	}
	if fr.killSwitch || fr.blockIPv6 {
		if fr.killSwitch || fr.dns.IsValid() { // the tunnel carries no IPv6
			rules.rejectDNS("APPVPN_KILL6", app, "")
		}
		rules.add("APPVPN_KILL6", "%s -o lo -j RETURN", app)
		for _, n := range slices.Concat(localNetworks6, fr.prefixes6) {
			rules.add("APPVPN_KILL6", "%s -d %s -j RETURN", app, n)
		}
		rules.add("APPVPN_KILL6", "%s -j REJECT", app)
	}
}

// placeholderDNS is where the apps' DNS is sent while there is no tunnel, whatever
// the provider: the kill switch blocks it there. It is a public resolver of a VPN
// provider, never the home one.
const placeholderDNS = nordDNS

// resolver returns where the apps' DNS is sent. Tunnel down: with the kill
// switch, the queries must still not reach the home resolver (they are
// rewritten, then blocked); without it, the apps use the home connection as if
// App VPN was not there (invalid address: no rewrite).
func (fr firewallRules) resolver() netip.Addr {
	if !fr.dns.IsValid() && fr.killSwitch {
		return netip.MustParseAddr(placeholderDNS)
	}
	return fr.dns
}

// uniqueUIDs sorts the UIDs and drops duplicates: two apps may share a user.
func uniqueUIDs(uids []int) []int {
	u := slices.Clone(uids)
	slices.Sort(u)
	return slices.Compact(u)
}
