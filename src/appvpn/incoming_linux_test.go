package appvpn

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

// from the VPN's side of the tunnel, asks an address of the NAS.
func (l lab) fromTunnel(network, addr, source string) string {
	l.t.Helper()
	mode, args := "ask", []string{network, addr}
	if source != "" {
		mode, args = "askfrom", append(args, source)
	}
	out, err := helper(mode, []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}, 0, args...).Output()
	if err != nil {
		l.t.Fatalf("helper: %v", err)
	}
	return string(out)
}

func (l lab) applyOpen(killSwitch bool, open openPort) {
	l.t.Helper()
	fr := firewallRules{uids: []int{appUID}, dns: netip.MustParseAddr("10.2.0.1"), killSwitch: killSwitch, blockIPv6: killSwitch, open: open}
	if err := applyRules(fr); err != nil {
		l.t.Fatal(err)
	}
}

// Another program may put a rule that accepts before ours, at any time.
func TestNetnsWhatEntersIsDroppedBeforeAnyOtherRuleCanAcceptIt(t *testing.T) {
	l := newLab(t)
	l.tunnelUp()
	l.sh("echo 1 > /proc/sys/net/ipv4/ip_forward")
	const port, published = 41641, 8081
	for _, open := range []openPort{{}, {port: 47047, tcp: true, udp: true}} {
		l.applyOpen(true, open)
		// An open port of the NAS, and one that leads to another machine.
		accept := []string{"INPUT -i appvpn0 -p udp --dport 41641 -j ACCEPT", "FORWARD -i appvpn0 -p udp -d 192.168.1.1 --dport 80 -j ACCEPT"}
		for _, rule := range accept {
			l.sh("iptables -w 5 -I " + rule)
		}
		const redirect = "PREROUTING -p udp --dport 8081 -j DNAT --to-destination 192.168.1.1:80"
		l.sh("iptables -w 5 -t nat -I " + redirect)
		accepted := func() (n [2]int) {
			for i, chain := range []string{"INPUT", "FORWARD"} {
				n[i], _ = strconv.Atoi(strings.Fields(l.sh("iptables -w 5 -nvxL " + chain + " 1"))[0])
			}
			return n
		}
		send := func() {
			for _, p := range []int{port, published} {
				l.fromTunnel("udp4", fmt.Sprintf("%s:%d", tunnelIP4, p), "")
			}
		}
		send()
		if n := accepted(); n != [2]int{} {
			t.Errorf("port %d: %v packets accepted by the rules of another program", open.port, n)
		}
		l.sh("iptables -w 5 -t mangle -F APPVPN_DST; ip route flush cache; conntrack -F 2>/dev/null || true")
		send()
		if n := accepted(); n[0] == 0 || n[1] == 0 {
			t.Errorf("port %d: %v packets without the chain: this proves nothing", open.port, n)
		}
		for _, rule := range accept {
			l.sh("iptables -w 5 -D " + rule)
		}
		l.sh("iptables -w 5 -t nat -D " + redirect)
	}
}
