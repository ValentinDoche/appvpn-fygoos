package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func connectedManager(t *testing.T, cfg Config) *Manager {
	m, _ := fakeManager(t, cfg)
	locked(m, func() { m.status = Status{State: StateConnected, DNS: nordDNS, PublicIP: testVPN} })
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
	m.leaks.test(context.Background(), probes)
	if r := m.leaks.result; r == nil || !r.NoLeak || r.DNSLeak || r.Resolver != testVPN || r.App != "Mine" {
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
		locked(m, func() { m.status.DNS = c.dns })
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			return ProbeResult{IP: testVPN, DNS: true, Resolver: testHomeResolver}, nil
		}
		m.leaks.test(context.Background(), probes)
		if r := m.leaks.result; r == nil || r.NoLeak || r.DNSLeak != c.leak || r.Inconclusive == c.leak {
			t.Errorf("%s with %s: %+v", c.provider, c.dns, r)
		}
		// The verdict says it; the home resolver itself is not shown.
		if out, err := json.Marshal(m.leaks.result); err != nil || strings.Contains(string(out), testHomeResolver) {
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
			m.leaks.test(context.Background(), probes)
			if dropped := m.leaks.result == nil; dropped != (change != nil) {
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
	m.leaks.test(context.Background(), probes)
}

func TestOnlyATestMadeWhileConnectedIsRemembered(t *testing.T) {
	for state, want := range map[string]string{StateConnected: verdictLeak, StateConnecting: "", StateError: ""} {
		m := connectedManager(t, oneApp())
		locked(m, func() { m.status.State = state })
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			return ProbeResult{IP: testHome, DNS: true}, nil
		}
		m.leaks.test(context.Background(), probes)
		v := m.View()
		if v.Leak == nil || !v.Leak.HomeIP || !m.leaks.proven {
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
	locked(m, func() { m.leaks.last = last })
	probes := goodProbes()
	probes.expected = func(context.Context, netip.Addr) netip.Addr {
		t.Error("the tunnel was asked while down")
		return netip.Addr{}
	}
	probes.app = func(context.Context, App, bool) (ProbeResult, error) { return ProbeResult{}, nil }
	m.leaks.test(context.Background(), probes)
	if r := m.leaks.result; r == nil || !r.Blocked || r.NoLeak || r.Inconclusive {
		t.Errorf("result %+v", r)
	}
	if m.leaks.last != last {
		t.Errorf("the last test made while connected is lost: %+v", m.leaks.last)
	}
}

func TestNoPassedTestIsShownWhileTheRulesFail(t *testing.T) {
	m, net := connected(t, oneApp())
	pass := func(when string) {
		t.Helper()
		locked(m, func() { m.status.PublicIP = testVPN })
		m.leaks.test(context.Background(), goodProbes())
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
	m.leaks.test(context.Background(), goodProbes())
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
	kept := m.leaks.result
	m.tick(time.Now(), true)
	m.wg.Wait()
	if m.leaks.result != kept {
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
		wg.Go(func() { m.leaks.test(context.Background(), probes) })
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
		locked(m, func() { m.status.State = state })
		probes := goodProbes()
		probes.home = func(context.Context, bool) ProbeResult {
			t.Errorf("%s: the home connection was asked", state)
			return ProbeResult{}
		}
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			t.Errorf("%s: the app was asked", state)
			return ProbeResult{IP: testHome}, nil
		}
		m.leaks.test(context.Background(), probes)
		if r := m.leaks.result; r == nil || r.Error == "" || r.HomeIP || r.DNSLeak || r.NoLeak || m.leaks.last != nil || m.leaks.proven {
			t.Errorf("%s: result %+v, last %+v", state, r, m.leaks.last)
		}
	}
}

func TestALeakTestFollowsEachConnectionAndEachRepair(t *testing.T) {
	m, net := connected(t, oneApp())
	if m.leaks.result == nil {
		t.Error("no test after the connection")
	}
	locked(m, func() { m.leaks.result = nil })
	net.change(func() { net.state.up = false })
	m.tick(time.Now(), false)
	m.wg.Wait()
	if m.leaks.result != nil {
		t.Error("a test runs before the server answers")
	}
	net.change(func() { net.state.handshake = net.state.handshake.Add(time.Second) })
	m.tick(time.Now(), false)
	m.wg.Wait()
	if m.leaks.result == nil {
		t.Error("no test after the repair")
	}
}

func TestAtMostOneLeakTestWaitsForTheRunningOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := connectedManager(t, oneApp())
		runs := 0
		home := m.leaks.probes.home
		m.leaks.probes.home = func(ctx context.Context, ask bool) ProbeResult {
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
		if runs != 2 || m.leaks.result == nil {
			t.Errorf("%d tests ran, want the first and the last; result %+v", runs, m.leaks.result)
		}
	})
}

func TestATestCutByTheClosedWindowKeepsTheLastResult(t *testing.T) {
	m := connectedManager(t, oneApp())
	last := &LeakResult{App: "Mine", NoLeak: true}
	locked(m, func() { m.leaks.result = last })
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
		m.leaks.test(ctx, probes)
		if m.leaks.result != last {
			t.Errorf("probe killed %v: result %+v", killed, m.leaks.result)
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
		m.leaks.test(context.Background(), goodProbes())
		if m.leaks.result == nil {
			t.Fatal("no result to lose")
		}
		locked(m, func() { m.leaks.last = &LastLeak{App: "Mine", Verdict: verdictNoLeak} })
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
	locked(m, func() { m.leaks.result = &LeakResult{App: "Mine", Blocked: true} })
	m.leaks.slot <- struct{}{} // the next test has to wait
	net.change(func() { net.state.handshake = net.state.handshake.Add(time.Second) })
	m.tick(time.Now(), false)
	expectState(t, "repaired", m, StateConnected)
	if v := m.View(); v.Leak != nil || !v.LeakRunning {
		t.Errorf("leak %+v, running %v", v.Leak, v.LeakRunning)
	}
	m.leaks.freeSlot()
	m.wg.Wait()
	if v := m.View(); v.LeakRunning || v.Leak == nil {
		t.Errorf("after the test: leak %+v, running %v", v.Leak, v.LeakRunning)
	}
}

func TestAProvenLeakGoesWithItsTunnelButNotWithAnAttemptThatHadNone(t *testing.T) {
	m, net := connected(t, oneApp())
	locked(m, func() { m.leaks.proven = true })
	expectProtection(t, "proven", m, protectionExposed)
	net.change(func() { net.state = tunnelState{} })
	m.tick(time.Now(), false)
	expectState(t, "tunnel lost at once", m, StateError)
	expectProtection(t, "its tunnel is gone", m, protectionBlocked)

	locked(m, func() {
		m.leaks.proven = true // by a test made while blocked
		m.retryLaterLocked(time.Now(), ErrProviderDown)
	})
	expectProtection(t, "no tunnel was there", m, protectionExposed)
}
