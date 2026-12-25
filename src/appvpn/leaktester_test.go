package appvpn

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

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

// leakLab is a leakTester without a Manager: its lock, and what the Manager would
// say of the connection.
type leakLab struct {
	leakTester
	lock    sync.Mutex
	setting leakSetting
}

func newLeakLab() *leakLab {
	l := &leakLab{setting: leakSetting{
		leakConditions: leakConditions{gen: 1, connected: true, killSwitch: true, ipv6Blocked: true},
		cfg:            oneApp(), status: Status{State: StateConnected, DNS: nordDNS, PublicIP: testVPN},
	}}
	l.leakTester = newLeakTester(&l.lock, func() leakSetting { return l.setting }, goodProbes())
	return l
}

func (l *leakLab) locked(do func()) {
	l.lock.Lock()
	defer l.lock.Unlock()
	do()
}

// answers makes the app show this address.
func (l *leakLab) answers(ip string) {
	l.probes.app = func(context.Context, App, bool) (ProbeResult, error) {
		return ProbeResult{IP: ip, DNS: true, Resolver: testVPN}, nil
	}
}

func TestAProvenLeakStaysUntilATestPassesOrItsTunnelIsGone(t *testing.T) {
	l := newLeakLab()
	run := func(when, ip, verdict string, proven bool) {
		t.Helper()
		l.answers(ip)
		l.test(t.Context(), l.probes)
		if l.result == nil || l.result.verdict() != verdict || l.last == nil || l.last.Verdict != verdict || l.proven != proven {
			t.Errorf("%s: result %+v, last %+v, proven %v", when, l.result, l.last, l.proven)
		}
	}
	run("the app shows the home address", testHome, verdictLeak, true)
	run("then nothing is certain", "", verdictInconclusive, true)
	run("then it passes", testVPN, verdictNoLeak, false)

	run("another leak", testHome, verdictLeak, true)
	l.locked(l.dropLocked)
	if l.result != nil || !l.proven || l.last == nil {
		t.Errorf("the rules changed: result %+v, last %+v, proven %v", l.result, l.last, l.proven)
	}
	run("still there", testHome, verdictLeak, true)
	l.locked(l.tunnelGoneLocked)
	if l.result != nil || l.proven || l.last == nil {
		t.Errorf("another tunnel: result %+v, last %+v, proven %v", l.result, l.last, l.proven)
	}
	l.locked(l.accountGoneLocked)
	if l.last != nil {
		t.Errorf("another account: last %+v", l.last)
	}
}

func TestAResultAboutAnotherConnectionOrOtherSettingsIsNotKept(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*leakSetting)
		ip     string
		kept   bool
	}{
		"nothing changes":            {func(*leakSetting) {}, testVPN, true},
		"another connection":         {func(s *leakSetting) { s.gen++ }, testVPN, false},
		"the tunnel is down":         {func(s *leakSetting) { s.connected = false }, testVPN, false},
		"kill switch":                {func(s *leakSetting) { s.killSwitch = false }, testVPN, false},
		"IPv6 block":                 {func(s *leakSetting) { s.ipv6Blocked = false }, testVPN, false},
		"passed, the rules fail":     {func(s *leakSetting) { s.rulesFailed = true }, testVPN, false},
		"a leak, the rules fail":     {func(s *leakSetting) { s.rulesFailed = true }, testHome, true},
		"what is no condition of it": {func(s *leakSetting) { s.status.Attempt++ }, testVPN, true},
	} {
		l := newLeakLab()
		l.answers(c.ip)
		answer := l.probes.app
		l.probes.app = func(ctx context.Context, app App, ask bool) (ProbeResult, error) {
			l.locked(func() { c.change(&l.setting) }) // it would wait for ever if the lock was held
			return answer(ctx, app, ask)
		}
		l.test(t.Context(), l.probes)
		if kept := l.result != nil; kept != c.kept || (l.last != nil) != c.kept {
			t.Errorf("%s: result %+v, last %+v", name, l.result, l.last)
		}
	}
}

func TestATestThatCannotRunSaysWhyAndRemembersNothing(t *testing.T) {
	for want, change := range map[string]func(*leakLab){
		"No app to test": func(l *leakLab) { l.probes.apps = func(Config) []App { return []App{{Title: "Mine", Missing: true}} } },
		"The test could not run": func(l *leakLab) {
			l.probes.app = func(context.Context, App, bool) (ProbeResult, error) { return ProbeResult{}, errors.New("killed") }
		},
		"You can test when the VPN is connected.": func(l *leakLab) { l.setting.connected, l.setting.killSwitch = false, false },
	} {
		l := newLeakLab()
		l.proven = true
		change(l)
		l.test(t.Context(), l.probes)
		if l.result == nil || l.result.Error != want || l.last != nil || !l.proven {
			t.Errorf("%s: result %+v, last %+v, proven %v", want, l.result, l.last, l.proven)
		}
	}
}

func TestOneTestRunsAndOneWaitsAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLeakLab()
		runs := 0
		home := l.probes.home
		l.probes.home = func(ctx context.Context, ask bool) ProbeResult {
			runs++ // one at a time, or the race detector says so
			time.Sleep(10 * time.Second)
			return home(ctx, ask)
		}
		var wg sync.WaitGroup
		if l.running() {
			t.Error("a test runs at first")
		}
		for range 5 {
			l.locked(func() { l.retestLocked(t.Context(), wg.Go) })
			synctest.Wait()
		}
		l.locked(func() {
			if !l.running() || !l.waiting {
				t.Errorf("running %v, waiting %v", l.running(), l.waiting)
			}
		})
		wg.Wait()
		if runs != 2 || l.running() || l.waiting || l.result == nil {
			t.Errorf("%d tests, running %v, waiting %v, result %+v", runs, l.running(), l.waiting, l.result)
		}
	})
}

func TestAStopEndsTheTestThatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLeakLab()
		l.probes.home = func(context.Context, bool) ProbeResult {
			t.Error("a test ran")
			return ProbeResult{}
		}
		l.slot <- struct{}{} // another test runs
		ctx, stop := context.WithCancel(t.Context())
		var wg sync.WaitGroup
		l.locked(func() { l.retestLocked(ctx, wg.Go) })
		synctest.Wait()
		stop()
		wg.Wait()
		if l.waiting || !l.running() {
			t.Errorf("waiting %v, the slot of the other test taken %v", l.waiting, l.running())
		}
	})
}
