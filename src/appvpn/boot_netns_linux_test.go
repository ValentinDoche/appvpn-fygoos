package appvpn

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// bootLab is the start of a NAS: nothing is up, not even lo, when the program runs
// as the boot runs it (block: false, it does not run). Then the network comes up
// with the app already sending.
func bootLab(t *testing.T, block bool) (*daemon, leakWatch) {
	needNamespace(t)
	path := filepath.Join(t.TempDir(), "block.json")
	b := oneApp().bootBlock()
	if len(b.UIDs) != 1 || b.UIDs[0] != appUID {
		t.Fatalf("users %v", b.UIDs)
	}
	if err := b.save(path); err != nil {
		t.Fatal(err)
	}
	early := lab{t: t}
	early.sh("ip link set lo down")
	d := early.daemon(os.Getenv("PATH"), oneApp())
	t.Cleanup(func() { Cleanup("") }) // also when the lab can't be built
	if block {
		if err := d.command("-boot", path).Run(); err != nil {
			t.Fatalf("-boot: %v", err)
		}
	}

	l := newLab(t)
	cfg := l.wireGuardFileAtHome()
	if err := cfg.save(d.dir); err != nil {
		t.Fatal(err)
	}
	d.lab, d.block = l, path
	return d, l.watchLeaks()
}

// networkUp is the home connection that comes up under traffic.
func (l lab) networkUp() {
	l.t.Helper()
	l.sh("ip link set home0 down")
	time.Sleep(300 * time.Millisecond)
	l.sh("ip link set home0 up; ip route replace default via 192.168.1.1; " +
		"ip -6 addr replace 2001:db8:1::2/64 dev home0 nodad; ip -6 route replace default via " + router6)
	time.Sleep(time.Second)
}

func TestNetnsBootBlocksTheAppsUntilAppVPNConnects(t *testing.T) {
	d, w := bootLab(t, true)
	w.expectNone("before App VPN", w.during(func() { time.Sleep(time.Second) }))
	w.expectNone("the network comes up", w.during(d.networkUp))
	w.expectNone("the boot runs again", w.during(func() {
		if err := d.command("-boot", d.block).Run(); err != nil {
			t.Error(err)
		}
	}))
	w.expectNone("App VPN starts", w.during(func() { d.start(); d.connected() }))
	w.expectNone("the boot runs again, connected", w.during(func() {
		if err := d.command("-boot", d.block).Run(); err != nil {
			t.Error(err)
		}
		d.connected()
	}))
	if log, err := os.ReadFile(d.file("log")); err != nil || strings.Contains(string(log), "were not blocked before") {
		t.Errorf("the block is not found by App VPN, err %v", err)
	}
}

func TestNetnsBootWithTheSettingsLostKeepsTheAppsBlocked(t *testing.T) {
	for name, block := range map[string]bool{"block in place": true, "block missing": false} {
		t.Run(name, func(t *testing.T) {
			d, w := bootLab(t, block)
			for _, name := range []string{configFile, configBackup} {
				if err := os.WriteFile(d.file(name), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			start := w.during(d.start)
			if block {
				w.expectNone("start", start)
			}
			time.Sleep(tailTime) // what an earlier connection still sends
			w.expectNone("started", w.during(func() { time.Sleep(time.Second) }))
		})
	}
}

// Without the block, the same steps must show a leak until App VPN starts, or the
// tests above prove nothing.
func TestNetnsBootWithoutTheBlockLetsTheAppsOut(t *testing.T) {
	d, w := bootLab(t, false)
	w.expectEvery("the network comes up", w.during(d.networkUp))
	d.start()
	d.connected()
	if log, err := os.ReadFile(d.file("log")); err != nil || !strings.Contains(string(log), "the apps were not blocked before App VPN started") {
		t.Errorf("App VPN does not say that the block was missing, err %v", err)
	}
}

func TestNetnsBootTheBlockIsInPlaceOnlyWithTheKillSwitch(t *testing.T) {
	l := newLab(t)
	expect := func(when string, want bool) {
		t.Helper()
		if got, err := blockInPlace([]int{appUID}); got != want || err != nil {
			t.Errorf("%s: %v, err %v", when, got, err)
		}
	}
	expect("no rule", false)
	l.apply(false, "", appUID)
	expect("kill switch off", false)
	l.apply(true, "", otherUID)
	expect("another user", false)
	l.apply(true, "", appUID, otherUID)
	expect("kill switch on", true)
	if err := removeFirewall(); err != nil {
		t.Fatal(err)
	}
	expect("routing alone", false)
	l.apply(true, "", appUID)
	if err := errors.Join(removeRouting(), removeRouting6()); err != nil {
		t.Fatal(err)
	}
	expect("firewall alone", false)
}

func TestNetnsBootTheRulesOfOtherProgramsEndUpBelowOursOnceAppVPNStarts(t *testing.T) {
	d, w := bootLab(t, true)
	const accept = "OUTPUT -m owner --uid-owner 21001 -j ACCEPT"
	d.sh("for t in filter mangle nat; do iptables -w 5 -t $t -I " + accept + "; done; ip6tables -w 5 -I " + accept +
		"; iptables -w 5 -I FORWARD -j ACCEPT; iptables -w 5 -t mangle -I POSTROUTING -j ACCEPT")
	t.Cleanup(func() {
		d.sh("for t in filter mangle nat; do iptables -w 5 -t $t -D " + accept + "; done; ip6tables -w 5 -D " + accept +
			"; iptables -w 5 -D FORWARD -j ACCEPT; iptables -w 5 -t mangle -D POSTROUTING -j ACCEPT")
	})
	// Without the routing, which these rules do not change: the firewall alone.
	noRouting := func() {
		if err := errors.Join(removeRouting(), removeRouting6()); err != nil {
			t.Fatal(err)
		}
	}
	noRouting()
	w.expectEvery("before App VPN", w.during(func() { time.Sleep(time.Second) }))
	// The connections opened meanwhile end soon, not in minutes.
	d.sh("echo 1 > /proc/sys/net/ipv4/tcp_orphan_retries")
	d.start()
	d.connected()
	time.Sleep(tailTime)
	w.expectNone("App VPN started", w.during(func() { time.Sleep(time.Second) }))
	d.signal(syscall.SIGTERM)
	w.expectNone("App VPN stopped, firewall alone", w.during(noRouting))
	for _, listing := range []string{"iptables -w 5 -S OUTPUT", "iptables -w 5 -S FORWARD", "iptables -w 5 -t mangle -S OUTPUT",
		"iptables -w 5 -t mangle -S POSTROUTING", "iptables -w 5 -t nat -S OUTPUT", "ip6tables -w 5 -S OUTPUT"} {
		_, rules, _ := strings.Cut(d.sh(listing), "\n") // after the policy
		other := strings.Index(rules, "ACCEPT")
		if last := strings.LastIndex(rules, "APPVPN_"); last < 0 || other < last {
			t.Errorf("%s: ours are not first:\n%s", listing, rules)
		}
	}
}
