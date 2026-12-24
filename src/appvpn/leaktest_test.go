//go:build linux

package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testHome         = "192.0.2.1"
	testHomeResolver = "203.0.113.17"
	testVPN          = "198.51.100.1"
)

func TestTheLeakVerdictNeedsTheHomeAddressAndTheResolver(t *testing.T) {
	const home, vpn, homeDNS, near = testHome, testVPN, testHomeResolver, "203.0.113.99"
	const vpnDNS, vpnNear, other = "198.18.7.10", "198.18.7.20", "198.18.9.9"
	on := leakConditions{connected: true, killSwitch: true, ipv6Blocked: true}
	open := leakConditions{connected: true}
	cut := leakConditions{killSwitch: true, ipv6Blocked: true}
	off := leakConditions{}
	const noLeak, leak, dnsLeak, inconclusive, cutOff = "no leak", "leak", "DNS leak", "inconclusive", "blocked"
	for _, c := range []struct {
		name                       string
		cond                       leakConditions
		ip, resolver               string // the app
		home, homeDNS, expectedDNS string
		ipv6, lookups, shared      bool
		want, shown                string
	}{
		{name: "VPN address and resolver", cond: on, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnDNS},
		{name: "resolver in the expected network", cond: on, ip: vpn, resolver: vpnNear, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnNear},
		{name: "resolver equal to the VPN address", cond: on, ip: vpn, resolver: vpn, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpn},
		{name: "home address", cond: on, ip: home, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: leak, shown: vpnDNS},
		{name: "home address unknown", cond: on, ip: vpn, resolver: vpnDNS, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},
		{name: "home address unknown, IPv6 open", cond: on, ip: vpn, resolver: vpnDNS, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: leak},
		{name: "IPv6 open though blocked", cond: on, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: leak, shown: vpnDNS},
		{name: "IPv6 open, not blocked", cond: open, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: inconclusive, shown: vpnDNS},
		{name: "address of neither home nor the VPN", cond: on, ip: "198.51.99.1", resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive, shown: vpnDNS},
		{name: "another address of the VPN's network", cond: on, ip: "198.51.100.9", resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnDNS},
		{name: "IPv6 resolver of the home network", cond: on, ip: vpn, resolver: "2001:db8:1:1::9", home: home, homeDNS: "2001:db8:1:1::1", expectedDNS: vpnDNS, want: dnsLeak},
		{name: "IPv6 resolver of another network", cond: on, ip: vpn, resolver: "2001:db8:1:2::9", home: home, homeDNS: "2001:db8:1:1::1", expectedDNS: vpnDNS, want: inconclusive},
		{name: "no address while connected", cond: on, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive, shown: vpnDNS},

		{name: "a resolver equal to the home address is a leak", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "also for a file with a public DNS", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, shared: true, want: dnsLeak},
		{name: "the home resolver is a leak", cond: on, ip: vpn, resolver: homeDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "a resolver in the home resolver's network is a leak", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "a leak without the expected answer", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, want: dnsLeak},
		{name: "inconclusive for a file with a public DNS", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, shared: true, want: inconclusive},
		{name: "a resolver seen from both the tunnel and home proves nothing", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: near, want: inconclusive},
		{name: "the same for a file with a public DNS", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: near, shared: true, want: inconclusive},
		{name: "the same, home address unknown", cond: on, ip: vpn, resolver: near, homeDNS: homeDNS, expectedDNS: near, want: inconclusive},
		{name: "the home address is a leak even as the tunnel's answer", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: home, want: dnsLeak},
		{name: "a missing resolver answer is never no leak", cond: on, ip: vpn, lookups: true, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},
		{name: "a missing home resolver is never no leak", cond: on, ip: vpn, resolver: vpnDNS, home: home, expectedDNS: vpnDNS, want: inconclusive},
		{name: "a missing expected answer is never no leak", cond: on, ip: vpn, resolver: vpn, home: home, homeDNS: homeDNS, want: inconclusive},
		{name: "an unknown resolver is never no leak", cond: on, ip: vpn, resolver: other, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},

		{name: "cut off by the kill switch", cond: cut, home: home, homeDNS: homeDNS, want: cutOff},
		{name: "cut off, home resolver unknown", cond: cut, home: home, want: cutOff},
		{name: "cut off, home address unknown", cond: cut, want: inconclusive},
		{name: "cut off, but lookups work", cond: cut, lookups: true, home: home, homeDNS: homeDNS, want: inconclusive},
		{name: "cut off, but DNS uses the home resolver", cond: cut, resolver: near, home: home, homeDNS: homeDNS, want: dnsLeak},
		{name: "no tunnel, no kill switch, no answer", cond: off, home: home, want: inconclusive},
		{name: "no tunnel, no kill switch, home address", cond: off, ip: home, home: home, lookups: true, want: leak},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := LeakResult{IP: c.ip, IPv6: c.ipv6, DNS: c.lookups || c.resolver != ""}
			r.judge(leakAnswers{leakConditions: c.cond, homeIP: parseAddr(c.home), homeResolver: parseAddr(c.homeDNS),
				expected: parseAddr(c.expectedDNS), vpnIP: parseAddr(vpn), sharedDNS: c.shared}, parseAddr(c.resolver))
			got := leak
			switch {
			case (r.NoLeak || r.Blocked) && (r.Inconclusive || r.DNSLeak || r.HomeIP) || r.NoLeak && r.Blocked:
				got = "contradiction"
			case r.Blocked:
				got = cutOff
			case r.NoLeak:
				got = noLeak
			case r.Inconclusive:
				got = inconclusive
			case r.DNSLeak:
				got = dnsLeak
			}
			if got != c.want || r.Resolver != c.shown {
				t.Errorf("%s, resolver %q; want %s, %q", got, r.Resolver, c.want, c.shown)
			}
			if (r.Cause != "") != (c.ipv6 && c.want == inconclusive) {
				t.Errorf("cause %q", r.Cause)
			}
		})
	}
}

func TestTheClientSubnetRecordIsIgnored(t *testing.T) {
	for _, c := range []struct {
		name    string
		records []string
		want    string
	}{
		{"client subnet first", []string{"edns0-client-subnet 192.0.2.0/24", "203.0.113.17"}, "203.0.113.17"},
		{"client subnet alone", []string{"edns0-client-subnet 192.0.2.0/24"}, ""},
		{"network, name and empty record", []string{"192.0.2.0/24", "example.com", ""}, ""},
		{"IPv6 resolver", []string{"2001:db8::1"}, "2001:db8::1"},
		{"no record", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := addrString(resolverIn(c.records)); got != c.want {
				t.Errorf("resolver %q, want %q", got, c.want)
			}
		})
	}
}

func TestAResolverThatDoesNotAnswerIsGivenUpAfterItsOwnTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		got := seenResolver(context.Background(), func(ctx context.Context, name string) ([]string, error) {
			if name != resolverName {
				t.Errorf("asked %q", name)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if got.IsValid() || time.Since(start) != resolverTimeout {
			t.Errorf("resolver %v after %v", got, time.Since(start))
		}
	})
}

func TestOnlyADNSReachableWithoutTheTunnelIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "10.2.0.1": false, "172.16.0.1": false, "192.168.1.1": false, "100.64.0.7": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}

// goodProbes answer as a working tunnel does, without the network.
func goodProbes() leakProbes {
	return leakProbes{
		apps: func(Config) []App { return []App{{Title: "Mine", UID: 21001}} },
		home: func(_ context.Context, ask bool) ProbeResult {
			p := ProbeResult{IP: testHome, DNS: true}
			if ask {
				p.Resolver = testHomeResolver
			}
			return p
		},
		app: func(_ context.Context, _ App, ask bool) (ProbeResult, error) {
			p := ProbeResult{IP: testVPN, DNS: true}
			if ask {
				p.Resolver = testVPN
			}
			return p, nil
		},
		expected: func(context.Context, netip.Addr) netip.Addr { return netip.MustParseAddr(testVPN) },
	}
}

func connectedManager(t *testing.T, cfg Config) *Manager {
	m, _ := fakeManager(t, cfg)
	m.status = Status{State: StateConnected, DNS: nordDNS, PublicIP: testVPN}
	return m
}

func TestAWorkingTunnelIsReportedAsNoLeakWithItsResolver(t *testing.T) {
	m := connectedManager(t, oneApp())
	probes := goodProbes()
	probes.expected = func(_ context.Context, dns netip.Addr) netip.Addr {
		if dns.String() != nordDNS {
			t.Errorf("asked %v, not the tunnel's DNS", dns)
		}
		return netip.MustParseAddr(testVPN)
	}
	m.leakTest(context.Background(), probes)
	if r := m.leak; r == nil || !r.NoLeak || r.DNSLeak || r.Resolver != testVPN || r.App != "Mine" {
		t.Errorf("result %+v", r)
	}
}

func TestAPublicDNSSharedWithHomeIsALeakUnlessItComesFromAFile(t *testing.T) {
	for _, c := range []struct {
		provider, dns string
		leak          bool
	}{
		{ProviderNordVPN, nordDNS, true},
		{ProviderWireGuard, "1.1.1.1", false},
		{ProviderWireGuard, "10.2.0.1", true},
		{ProviderProton, "1.1.1.1", false}, // a file without DNS
		{ProviderProton, "10.2.0.1", true},
		{ProviderIPVanish, "198.18.0.1", false},
		{ProviderSurfshark, surfsharkDNS[0], true},
	} {
		cfg := oneApp()
		cfg.Provider = c.provider
		m := connectedManager(t, cfg)
		m.status.DNS = c.dns
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			return ProbeResult{IP: testVPN, DNS: true, Resolver: testHomeResolver}, nil
		}
		m.leakTest(context.Background(), probes)
		if r := m.leak; r == nil || r.NoLeak || r.DNSLeak != c.leak || r.Inconclusive == c.leak {
			t.Errorf("%s with %s: %+v", c.provider, c.dns, r)
		}
		// The verdict says it; the home resolver itself is not shown.
		if out, err := json.Marshal(m.leak); err != nil || strings.Contains(string(out), testHomeResolver) {
			t.Errorf("result %s, err %v", out, err)
		}
	}
}

func TestAResultFromAnOlderConnectionIsDropped(t *testing.T) {
	for name, change := range map[string]func(*Manager){
		"new connection":       func(m *Manager) { m.gen++ },
		"kill switch changed":  func(m *Manager) { m.cfg.KillSwitch = false },
		"tunnel no longer up":  func(m *Manager) { m.status.State = StateError },
		"nothing, as expected": nil,
	} {
		for _, failed := range []bool{false, true} {
			m := connectedManager(t, oneApp())
			probes := goodProbes()
			answer := probes.app
			probes.app = func(ctx context.Context, app App, ask bool) (ProbeResult, error) {
				if change != nil {
					m.mu.Lock()
					change(m)
					m.mu.Unlock()
				}
				if failed {
					return ProbeResult{}, errors.New("killed")
				}
				return answer(ctx, app, ask)
			}
			m.leakTest(context.Background(), probes)
			if dropped := m.leak == nil; dropped != (change != nil) {
				t.Errorf("%s, probe failed %v: dropped %v", name, failed, dropped)
			}
		}
	}
}

func TestTheAppIsNotAskedOnceTheConnectionChanged(t *testing.T) {
	m := connectedManager(t, oneApp())
	probes := goodProbes()
	home := probes.home
	probes.home = func(ctx context.Context, ask bool) ProbeResult {
		m.mu.Lock()
		m.gen++
		m.mu.Unlock()
		return home(ctx, ask)
	}
	probes.app = func(context.Context, App, bool) (ProbeResult, error) {
		t.Error("the app was asked")
		return ProbeResult{}, nil
	}
	m.leakTest(context.Background(), probes)
}

func TestOnlyATestMadeWhileConnectedIsRemembered(t *testing.T) {
	for state, want := range map[string]string{StateConnected: verdictLeak, StateConnecting: "", StateError: ""} {
		m := connectedManager(t, oneApp())
		m.status.State = state
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			return ProbeResult{IP: testHome, DNS: true}, nil
		}
		m.leakTest(context.Background(), probes)
		v := m.View()
		if v.Leak == nil || !v.Leak.HomeIP || !m.leaking {
			t.Errorf("%s: a leak must be shown in any state: %+v", state, v.Leak)
		}
		got := ""
		if v.LastLeak != nil {
			got = v.LastLeak.Verdict
		}
		if got != want {
			t.Errorf("%s: remembered %q, want %q", state, got, want)
		}
	}
}

func TestATestWithTheVPNDownAndTheKillSwitchOnSaysBlocked(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	last := &LastLeak{App: "Mine", Verdict: verdictNoLeak}
	m.lastLeak = last
	probes := goodProbes()
	probes.expected = func(context.Context, netip.Addr) netip.Addr {
		t.Error("the tunnel was asked while down")
		return netip.Addr{}
	}
	probes.app = func(context.Context, App, bool) (ProbeResult, error) { return ProbeResult{}, nil }
	m.leakTest(context.Background(), probes)
	if r := m.leak; r == nil || !r.Blocked || r.NoLeak || r.Inconclusive {
		t.Errorf("result %+v", r)
	}
	if m.lastLeak != last {
		t.Errorf("the last test made while connected is lost: %+v", m.lastLeak)
	}
}

func TestNoPassedTestIsShownWhileTheRulesFail(t *testing.T) {
	m, net := connected(t, oneApp())
	pass := func(when string) {
		t.Helper()
		m.status.PublicIP = testVPN
		m.leakTest(context.Background(), goodProbes())
		if v := m.View(); v.Leak == nil || !v.Leak.NoLeak {
			t.Fatalf("%s: %+v", when, v.Leak)
		}
	}
	expectNone := func(when string) {
		t.Helper()
		expectProtection(t, when, m, protectionUnknown)
		if v := m.View(); v.Leak != nil {
			t.Errorf("%s: %+v", when, v.Leak)
		}
	}
	pass("connected")
	net.change(func() { net.fail = errors.New("locked") })
	m.tick(time.Now(), true)
	expectNone("rules failed")
	m.leakTest(context.Background(), goodProbes())
	expectNone("a test made meanwhile")

	net.change(func() { net.fail = nil })
	net.take()
	m.tick(time.Now(), false)
	m.wg.Wait()
	expectCalls(t, "rules back", net.take(), inPlace)
	expectProtection(t, "rules back", m, protectionProtected)
	if v := m.View(); v.Leak == nil || !v.Leak.NoLeak {
		t.Errorf("not tested again: %+v", v.Leak)
	}
	kept := m.leak
	m.tick(time.Now(), true)
	m.wg.Wait()
	if m.leak != kept {
		t.Error("tested again though the rules did not fail")
	}
}

func TestLeakTestsRunOneAtATime(t *testing.T) {
	m := connectedManager(t, oneApp())
	var mu sync.Mutex
	running, runs := 0, 0
	probes := goodProbes()
	answer := probes.app
	probes.app = func(ctx context.Context, app App, ask bool) (ProbeResult, error) {
		mu.Lock()
		running++
		runs++
		if running > 1 {
			t.Error("two leak tests at once")
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return answer(ctx, app, ask)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { m.leakTest(context.Background(), probes) })
	}
	wg.Wait()
	if runs != 3 {
		t.Errorf("%d tests ran, want 3", runs)
	}
}

func TestTheKillSwitchCountsAsAnIPv6Block(t *testing.T) {
	cfg := oneApp()
	cfg.BlockIPv6 = false
	m, _ := fakeManager(t, cfg)
	if v := m.View(); !v.IPv6Blocked || v.BlockIPv6 {
		t.Errorf("in effect %v, option %v", v.IPv6Blocked, v.BlockIPv6)
	}
}

func TestNothingIsAskedAndNoLeakReportedWithoutTunnelNorKillSwitch(t *testing.T) {
	for _, state := range []string{StateConnecting, StateError, StateDisconnected} {
		cfg := oneApp()
		cfg.KillSwitch = false
		m := connectedManager(t, cfg)
		m.status.State = state
		probes := goodProbes()
		probes.home = func(context.Context, bool) ProbeResult {
			t.Errorf("%s: the home connection was asked", state)
			return ProbeResult{}
		}
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			t.Errorf("%s: the app was asked", state)
			return ProbeResult{IP: testHome}, nil
		}
		m.leakTest(context.Background(), probes)
		if r := m.leak; r == nil || r.Error == "" || r.HomeIP || r.DNSLeak || r.NoLeak || m.lastLeak != nil || m.leaking {
			t.Errorf("%s: result %+v, last %+v", state, r, m.lastLeak)
		}
	}
}

func TestALeakTestFollowsEachConnectionAndEachRepair(t *testing.T) {
	m, net := connected(t, oneApp())
	if m.leak == nil {
		t.Error("no test after the connection")
	}
	m.leak = nil
	net.change(func() { net.state.up = false })
	m.tick(time.Now(), false)
	m.wg.Wait()
	if m.leak != nil {
		t.Error("a test runs before the server answers")
	}
	net.change(func() { net.state.handshake = net.state.handshake.Add(time.Second) })
	m.tick(time.Now(), false)
	m.wg.Wait()
	if m.leak == nil {
		t.Error("no test after the repair")
	}
}

func TestAtMostOneLeakTestWaitsForTheRunningOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := connectedManager(t, oneApp())
		runs := 0
		home := m.probes.home
		m.probes.home = func(ctx context.Context, ask bool) ProbeResult {
			runs++ // one at a time
			time.Sleep(10 * time.Second)
			return home(ctx, ask)
		}
		for range 50 {
			m.mu.Lock()
			m.retestLocked()
			m.mu.Unlock()
			synctest.Wait()
		}
		m.wg.Wait()
		if runs != 2 || m.leak == nil {
			t.Errorf("%d tests ran, want the first and the last; result %+v", runs, m.leak)
		}
	})
}

func TestATestCutByTheClosedWindowKeepsTheLastResult(t *testing.T) {
	m := connectedManager(t, oneApp())
	last := &LeakResult{App: "Mine", NoLeak: true}
	m.leak = last
	for _, killed := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			cancel()
			if killed {
				return ProbeResult{}, errors.New("killed")
			}
			return ProbeResult{}, nil
		}
		m.leakTest(ctx, probes)
		if m.leak != last {
			t.Errorf("probe killed %v: result %+v", killed, m.leak)
		}
	}
}

func TestNoVerdictIsLeftOnceTheTunnelIsLost(t *testing.T) {
	for _, c := range []struct {
		name  string
		after time.Duration
		lose  func(*fakeNetwork)
	}{
		{"interface gone soon", 0, func(n *fakeNetwork) { n.state = tunnelState{} }},
		{"interface gone later", stableAfter + time.Second, func(n *fakeNetwork) { n.state = tunnelState{} }},
		{"interface set down", 0, func(n *fakeNetwork) { n.state.up = false }},
		{"interface that can't be repaired", 0, func(n *fakeNetwork) { n.state.up, n.repairErr = false, errors.New("busy") }},
		{"silent server", handshakeMaxAge + time.Second, func(*fakeNetwork) {}},
	} {
		m, net := connected(t, oneApp())
		m.leakTest(context.Background(), goodProbes())
		if m.leak == nil {
			t.Fatal("no result to lose")
		}
		m.lastLeak = &LastLeak{App: "Mine", Verdict: verdictNoLeak}
		net.change(func() { c.lose(net) })
		m.tick(time.Now().Add(c.after), false)
		if v := m.View(); v.Leak != nil || v.LastLeak == nil {
			t.Errorf("%s: leak %+v, last %+v", c.name, v.Leak, v.LastLeak)
		}
	}
}

func TestATestMadeWhileBlockedIsNotShownOnceConnected(t *testing.T) {
	m, net := connected(t, oneApp())
	net.change(func() { net.state.up = false })
	m.tick(time.Now(), false)
	m.leak = &LeakResult{App: "Mine", Blocked: true}
	m.leakSlot <- struct{}{} // the next test has to wait
	net.change(func() { net.state.handshake = net.state.handshake.Add(time.Second) })
	m.tick(time.Now(), false)
	expectState(t, "repaired", m, StateConnected)
	if v := m.View(); v.Leak != nil || !v.LeakRunning {
		t.Errorf("leak %+v, running %v", v.Leak, v.LeakRunning)
	}
	m.freeLeakSlot()
	m.wg.Wait()
	if v := m.View(); v.LeakRunning || v.Leak == nil {
		t.Errorf("after the test: leak %+v, running %v", v.Leak, v.LeakRunning)
	}
}

func TestThePublicIPCheckLeavesNoConnectionOpen(t *testing.T) {
	var mu sync.Mutex
	opened, open := 0, map[net.Conn]bool{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"ip":"198.51.100.1"}`))
	}))
	srv.Config.ConnState = func(c net.Conn, state http.ConnState) {
		mu.Lock()
		defer mu.Unlock()
		switch state {
		case http.StateNew:
			opened++
			open[c] = true
		case http.StateClosed:
			delete(open, c)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	for range 3 {
		resp, err := publicIPClient(new(net.Dialer)).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		var ins struct{ IP string }
		if err := json.NewDecoder(resp.Body).Decode(&ins); err != nil || ins.IP != testVPN {
			t.Fatalf("answer %+v, %v", ins, err)
		}
		resp.Body.Close()
	}
	// The server sees the end of a connection a little after the client.
	left := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(open)
	}
	for end := time.Now().Add(3 * time.Second); left() > 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if n := left(); n != 0 || opened != 3 {
		t.Errorf("%d connections opened, %d still open", opened, n)
	}
}
