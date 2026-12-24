package appvpn

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// closeConnections opens connections, waits for a line, then sends and closes
// them all at once, as an app that stops: the server still sends, and the last
// packets are still to be sent.
func closeConnections(network, addr, device string) {
	d := net.Dialer{Timeout: time.Second, Control: func(_, _ string, c syscall.RawConn) (err error) {
		c.Control(func(fd uintptr) {
			if err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, appTag); err == nil && network[3] == '6' {
				err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_TCLASS, appTag)
			}
			if err == nil && device != "" {
				err = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
			}
		})
		return err
	}}
	var conns []net.Conn
	for range 20 {
		conn, err := d.Dial(network, addr)
		if err != nil {
			panic(err)
		}
		go io.Copy(io.Discard, conn) // closed with something unread, it would only be reset
		conns = append(conns, conn)
	}
	fmt.Println("ready")
	os.Stdin.Read(make([]byte, 1))
	for _, conn := range conns {
		conn.Write([]byte("last words"))
		conn.Close()
	}
	fmt.Println(`{}`)
	time.Sleep(3 * time.Second)
}

// closing starts closeConnections as the app; the function returned closes them.
func (l lab) closing(network, addr, device string) func() {
	l.t.Helper()
	cmd := helper("close", nil, appUID, network, addr, device)
	r := l.reporter(cmd)
	l.t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return func() { r.read() }
}

func TestNetnsWhatTheKernelAnswersForAClosedSocketStaysInTheTunnel(t *testing.T) {
	const noRule, noChain = "ip rule del priority 5098", "iptables -w 5 -t mangle -F APPVPN_SRC"
	for _, killSwitch := range []bool{true, false} {
		t.Run(fmt.Sprintf("kill switch %v", killSwitch), func(t *testing.T) {
			l := newLab(t)
			l.apply(killSwitch, "10.2.0.1", appUID)
			if err := tunnelUp(l.wireGuardAtHome(51820)); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(routeTunnel(), allowLoopbackDNS()); err != nil {
				t.Fatal(err)
			}
			// Sent by no user: neither the rules of an app nor the refusal of the others.
			answers := []string{"-p tcp --tcp-flags RST RST", "-p icmp"}
			for _, a := range answers {
				rule := "POSTROUTING -o appvpn0 " + a + " -m owner ! --uid-owner 0-4294967294"
				l.sh("iptables -w 5 -t mangle -A " + rule)
				defer func() { l.sh("iptables -w 5 -t mangle -D " + rule) }()
			}
			// A question whose socket is closed before the answer: an ICMP error.
			l.sh("echo 0 > /proc/sys/net/ipv4/icmp_ratelimit") // the traffic uses it up
			unanswered := fmt.Sprintf("for i in $(seq 20); do setpriv --reuid %d --clear-groups bash -c 'echo x > /dev/udp/1.1.1.1/80'; done", appUID)
			// The traffic closes connections all the time while the server still sends.
			w := l.watchLeaks()
			step := func(when, do string) {
				t.Helper()
				l.apply(killSwitch, "10.2.0.1", appUID)
				k := w.during(func() { l.sh(do); time.Sleep(2 * time.Second) })
				t.Logf("%s: %s", when, k)
				// With the kill switch off, "from the tunnel's address" is the only promise.
				if killSwitch && k.of("app ") > 0 {
					t.Errorf("%s: LEAK of %d packets: %s", when, k.of("app "), k)
				}
			}
			step("both", unanswered)
			for i, line := range strings.Split(strings.TrimSpace(l.sh("iptables -w 5 -t mangle -nvxL POSTROUTING | grep appvpn0")), "\n")[:len(answers)] {
				if strings.Fields(line)[0] == "0" {
					t.Errorf("the server is not told that a connection is closed (%s): %s", answers[i], line)
				}
			}
			step("firewall alone", noRule)
			step("rule alone", noChain)
			step("routes to the tunnel lost", "ip route del default dev appvpn0 table 5180; ip route del default dev appvpn0 table 5181")
			if err := routeTunnel(); err != nil {
				t.Fatal(err)
			}
			l.expect("another user", otherUID, "tcp4", "1.1.1.1:80", "home")
			if out, _ := helper("askfrom", nil, otherUID, "tcp4", "1.1.1.1:80", tunnelIP4).Output(); string(out) != "blocked" {
				t.Errorf("another user that takes the tunnel's address reaches %q", out)
			}

			// Without both, resets leave by the home connection: the counter sees them.
			l.apply(killSwitch, "10.2.0.1", appUID)
			w.home.read()
			l.sh(noRule + "; " + noChain + "; " + unanswered)
			time.Sleep(time.Second)
			if k := w.home.read(); k.Counts[kernelAnswer+" tcp4"] == 0 || k.Counts[kernelAnswer+" ip4 proto 1"] == 0 {
				t.Errorf("the counter sees no reset or no ICMP error: %v", k.Counts)
			}
			l.apply(killSwitch, "10.2.0.1", appUID)
			time.Sleep(settle)
			step("tunnel gone", "ip link del appvpn0")
			step("rules applied after it", "true")
		})
	}
}

// guard returns what guards the tunnel's address: its rule and its two DROPs.
func (l lab) guard() string {
	l.t.Helper()
	return l.sh("ip -4 rule show priority 5098; iptables -w 5 -t mangle -S APPVPN_SRC | grep DROP || true")
}

// A VPN file may give any address, even the NAS's own: guarding it would cut the
// NAS off its network.
func TestNetnsAnAddressThatTheNASAlreadyHasIsNotGuarded(t *testing.T) {
	l := newLab(t)
	l.sh("ip link add appvpn0 type dummy; ip addr add 192.168.1.2/32 dev appvpn0; ip link set appvpn0 up")
	l.apply(true, "10.2.0.1", appUID)
	check := func(when string) {
		t.Helper()
		if got := l.guard(); got != "" {
			t.Errorf("%s: guarded:\n%s", when, got)
		}
		for _, addr := range []string{"1.1.1.1:80", "192.168.1.1:80"} {
			l.expect(when, otherUID, "tcp4", addr, "home")
		}
		l.expect(when, appUID, "tcp4", "1.1.1.1:80", "blocked")
	}
	if err := guardAddress(netip.MustParseAddr("192.168.1.2")); err != nil {
		t.Fatal(err)
	}
	check("tunnel set up")
	l.apply(true, "10.2.0.1", appUID) // every 30 s
	check("rules applied again")
}

// guardedLab has rules and a tunnel whose address is guarded.
func guardedLab(t *testing.T) (l lab, guard string) {
	t.Helper()
	l = newLab(t)
	l.apply(true, "10.2.0.1", appUID)
	l.sh("ip link add appvpn0 type dummy")
	if err := configureLink(TunnelConfig{Address: netip.MustParsePrefix(tunnelIP4 + "/32")}); err != nil {
		t.Fatal(err)
	}
	guard = l.guard()
	if strings.Count(guard, "lookup 5181") != 1 || strings.Count(guard, "DROP") != 2 {
		t.Fatalf("want one rule and two DROPs:\n%s", guard)
	}
	return l, guard
}

func TestNetnsTheGuardOfTheTunnelsAddressGoesWithTheTunnel(t *testing.T) {
	l, _ := guardedLab(t)
	tunnelDown()
	if got := l.guard(); got != "" {
		t.Errorf("left after the tunnel:\n%s", got)
	}
}

func TestNetnsTheGuardStaysWhenTheTunnelsAddressCannotBeRead(t *testing.T) {
	l, guard := guardedLab(t)
	fr := firewallRules{uids: []int{appUID, otherUID}, killSwitch: true, blockIPv6: true}
	unreadable := errors.New("unreadable")
	if err := applyRulesFor(fr, netip.Addr{}, unreadable); !errors.Is(err, unreadable) {
		t.Errorf("err = %v, want the failed read", err)
	}
	if got := l.guard(); got != guard {
		t.Errorf("guard:\n%s\nwant:\n%s", got, guard)
	}
	l.expect("the other rules are applied", otherUID, "tcp4", "1.1.1.1:80", "blocked")
	if err := applyRulesFor(fr, netip.Addr{}, nil); err != nil {
		t.Error(err)
	}
	if got := l.guard(); got != "" {
		t.Errorf("no address any more, but guarded:\n%s", got)
	}
}

func TestNetnsTheIPv6BlockHoldsByTheRoutingAloneAndReplacesTheOneOfAnOlderVersion(t *testing.T) {
	l := newLab(t)
	apply := func(prefixes ...string) string {
		t.Helper()
		if err := applyRouting6(firewallRules{uids: []int{appUID}, killSwitch: true, prefixes6: prefixes}); err != nil {
			t.Fatal(err)
		}
		return l.sh("ip -6 rule")
	}
	check := func(when string) {
		t.Helper()
		for _, bound := range []string{"", " oif home0"} {
			l.route6(when, appUID, webIP6+bound, false)
			l.route6(when, otherUID, webIP6+bound, true)
			l.route6(when, appUID, router6+bound, true)
			for _, port := range []string{"53", "853"} {
				for _, proto := range protocols {
					l.route6(when, appUID, router6+" ipproto "+proto+" dport "+port+bound, false)
				}
			}
		}
	}
	wanted := apply("2001:db8:1::/64")
	check("new")
	if err := removeRouting6(); err != nil {
		t.Fatal(err)
	}
	l.sh(fmt.Sprintf("ip -6 route add unreachable default metric %s table 5182; ip -6 route add throw 2001:db8:1::/64 table 5182; "+
		"ip -6 rule add priority 5100 uidrange %d-%d lookup 5182", barrierMetric, appUID, appUID))
	if got := apply("2001:db8:1::/64"); got != wanted {
		t.Errorf("after an older version:\n%s\nwant:\n%s", got, wanted)
	}
	check("after an older version")
	if routes := l.sh("ip -6 route show table 5182 2>/dev/null || true"); routes != "" {
		t.Errorf("routes left:\n%s", routes)
	}

	l.sh("ip -6 rule del priority 5102 lookup 5182 nop")
	l.route6("the end of the rules is gone", appUID, router6, false)
	apply("2001:db8:1::/64")
	check("put back")
	apply("2001:db8:2::/64")
	l.route6("the home prefix changed", appUID, router6, false)
	l.route6("the home prefix changed", appUID, "2001:db8:2::1", true) // by the default route here
}

//go:embed testdata/rules_0.4.0-2.sh
var rulesOf040 string

func TestNetnsOneApplyReplacesTheRulesOfAnOlderVersion(t *testing.T) {
	for _, c := range []struct {
		name  string
		clean bool
	}{{"upgrade", true}, {"downgrade, then upgrade", false}} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t)
			rules := func() string {
				return stripCounters(l.sh("iptables-save | grep APPVPN; ip6tables-save | grep APPVPN; ip -4 rule; ip -6 rule; " +
					"for t in 5180 5181 5182; do ip -4 route show table $t; ip -6 route show table $t; done 2>/dev/null || true"))
			}
			l.apply(true, "", appUID)
			want := rules()
			if c.clean {
				if err := Cleanup(""); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := exec.Command("bash", "-c", rulesOf040).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if old := l.sh("ip -6 rule"); !strings.Contains(old, fmt.Sprintf("5100:\tfrom all uidrange %d-%d lookup 5182\n", appUID, appUID)) {
				t.Fatalf("not the rules of the older version:\n%s", old)
			}

			w := l.watchLeaks()
			w.expectNone("older version", w.during(func() {}))
			w.expectNone("replaced", w.during(func() { l.apply(true, "", appUID) }))
			applies := 1
			for got := rules(); got != want && applies < 10; applies++ {
				if applies == 1 {
					t.Errorf("after one apply:\n%s\nwant:\n%s", got, want)
				}
				l.apply(true, "", appUID)
				got = rules()
			}
			if applies != 1 {
				t.Errorf("%d applies until the rules are the wanted ones, want 1", applies)
			}
		})
	}
}

func TestNetnsAConnectionOpenBeforeTheProtectionSendsNothingMoreOnceClosed(t *testing.T) {
	const noFirewall6 = "ip6tables -w 5 -F APPVPN_KILL6"
	for _, c := range []struct{ name, network, ip, device, without string }{
		{"IPv4", "tcp4", "1.1.1.1", "", "true"},
		{"IPv4, bound to the home interface", "tcp4", "1.1.1.1", "home0", "true"},
		{"IPv6", "tcp6", "[" + webIP6 + "]", "", "true"},
		{"IPv6, bound to the home interface", "tcp6", "[" + webIP6 + "]", "home0", "true"},
		{"IPv6, routing alone", "tcp6", "[" + webIP6 + "]", "", noFirewall6},
		{"IPv6, bound to the home interface, routing alone", "tcp6", "[" + webIP6 + "]", "home0", noFirewall6},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t)
			end := l.closing(c.network, c.ip+":"+streaming, c.device)
			l.apply(true, "", appUID)
			l.sh(c.without)
			w := l.watchLeaks()
			k := w.during(func() { end(); time.Sleep(2 * time.Second) })
			t.Logf("%s", k)
			if k.of("app ") > 0 {
				t.Errorf("LEAK of %d packets: %s", k.of("app "), k)
			}
		})
	}
}
