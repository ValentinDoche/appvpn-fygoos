//go:build linux

package appvpn

import (
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
)

// Firewall chains, all named APPVPN_*:
//   - APPVPN_MARK, APPVPN_DNS: the apps' DNS goes to the provider's resolver.
//   - APPVPN_NAT: source NAT on the tunnel.
//   - APPVPN_KILL: kill switch, the apps reach only lo, the tunnel and local
//     networks; the tunnel's encrypted packets are let out.
//   - APPVPN_KILL6: IPv6 block, local prefixes allowed.
//   - APPVPN_ONLY, APPVPN_FWD: the tunnel is reserved to the selected apps
//     (and to App VPN's own IP check, marked probeMark).
type firewallChain struct{ cmd, table, parent, name string }

var chains = []firewallChain{
	{"iptables", "mangle", "OUTPUT", "APPVPN_MARK"},
	{"iptables", "nat", "OUTPUT", "APPVPN_DNS"},
	{"iptables", "nat", "POSTROUTING", "APPVPN_NAT"},
	{"iptables", "filter", "OUTPUT", "APPVPN_KILL"},
	{"iptables", "filter", "OUTPUT", "APPVPN_ONLY"},
	{"iptables", "filter", "FORWARD", "APPVPN_FWD"},
	{"ip6tables", "filter", "OUTPUT", "APPVPN_KILL6"},
}

var localNetworks6 = []string{"fe80::/10", "fc00::/7"}

type firewallRules struct {
	uids       []int
	dns        netip.Addr
	killSwitch bool
	blockIPv6  bool
}

func applyFirewall(fr firewallRules) error {
	removeFirewall()
	var b batch
	for _, c := range chains {
		b.run(c.cmd, "-t", c.table, "-N", c.name)
		b.run(c.cmd, "-t", c.table, "-I", c.parent, "-j", c.name)
	}
	ipt := func(args ...string) { b.run("iptables", args...) }
	ip6 := func(args ...string) { b.run("ip6tables", args...) }

	ipt("-t", "nat", "-A", "APPVPN_NAT", "-o", tunnelIf, "-j", "MASQUERADE")
	ipt("-A", "APPVPN_KILL", "-m", "mark", "--mark", encryptedMarkStr, "-j", "RETURN")
	ipt("-A", "APPVPN_ONLY", "!", "-o", tunnelIf, "-j", "RETURN")
	ipt("-A", "APPVPN_ONLY", "-m", "mark", "--mark", probeMarkStr, "-j", "RETURN")
	ipt("-A", "APPVPN_FWD", "-o", tunnelIf, "-j", "REJECT")

	local6 := append(append([]string{}, localNetworks6...), localPrefixes6()...)
	for _, uid := range fr.uids {
		// owner builds a rule appended to table/chain for this app's user.
		owner := func(table, chain string, rule ...string) []string {
			return append([]string{"-t", table, "-A", chain, "-m", "owner", "--uid-owner", strconv.Itoa(uid)}, rule...)
		}
		for _, proto := range []string{"udp", "tcp"} {
			ipt(owner("mangle", "APPVPN_MARK", "!", "-d", "127.0.0.0/8", "-p", proto, "--dport", "53", "-j", "MARK", "--set-xmark", dnsMark)...)
			ipt(owner("nat", "APPVPN_DNS", "!", "-d", "127.0.0.0/8", "-p", proto, "--dport", "53", "-j", "DNAT", "--to-destination", fr.dns.String())...)
		}
		ipt(owner("filter", "APPVPN_ONLY", "-j", "RETURN")...)
		if fr.killSwitch {
			ipt(owner("filter", "APPVPN_KILL", "-o", "lo", "-j", "RETURN")...)
			ipt(owner("filter", "APPVPN_KILL", "-o", tunnelIf, "-j", "RETURN")...)
			for _, n := range localNetworks {
				ipt(owner("filter", "APPVPN_KILL", "-d", n, "-j", "RETURN")...)
			}
			ipt(owner("filter", "APPVPN_KILL", "-j", "REJECT")...)
		}
		if fr.blockIPv6 {
			ip6(owner("filter", "APPVPN_KILL6", "-o", "lo", "-j", "RETURN")...)
			for _, n := range local6 {
				ip6(owner("filter", "APPVPN_KILL6", "-d", n, "-j", "RETURN")...)
			}
			ip6(owner("filter", "APPVPN_KILL6", "-j", "REJECT")...)
		}
	}
	ipt("-A", "APPVPN_ONLY", "-j", "REJECT")
	return b.err()
}

func removeFirewall() {
	for _, c := range chains {
		for remove(c.cmd, "-t", c.table, "-D", c.parent, "-j", c.name) {
		}
		remove(c.cmd, "-t", c.table, "-F", c.name)
		remove(c.cmd, "-t", c.table, "-X", c.name)
	}
}

// localPrefixes6 lists the NAS's global IPv6 prefixes (the home network), so
// local clients still reach the apps over IPv6.
func localPrefixes6() []string {
	out, err := exec.Command("ip", "-6", "-o", "addr", "show", "scope", "global").Output()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var res []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[1] == tunnelIf || f[1] == "lo" {
			continue
		}
		p, err := netip.ParsePrefix(f[3])
		if err != nil || p.Bits() == 128 {
			continue
		}
		if s := p.Masked().String(); !seen[s] {
			seen[s] = true
			res = append(res, s)
		}
	}
	return res
}

// Cleanup removes the tunnel, the routing rules and the firewall chains.
func Cleanup() {
	removeFirewall()
	removeRouting()
	tunnelDown()
}
