package appvpn

import (
	"context"
	"sync"
	"time"
)

// leakTester makes the leak tests, one at a time, and keeps their results. It has
// no lock of its own: mu is the one of the Manager, because a result is worth
// something only for the connection and the settings that it was made with, which
// must not change while it is kept. Methods ending in Locked are called with it
// held; the others take it, and never hold it while they measure.
type leakTester struct {
	mu            sync.Locker
	settingLocked func() leakSetting
	probes        leakProbes
	slot          chan struct{} // held by the running test; without mu

	// Guarded by mu.
	waiting bool        // a test waits for the slot: no need for another
	result  *LeakResult // replaced, never changed; nil: none for the rules and the tunnel in place
	last    *LastLeak   // the last verdict, kept once result is dropped
	proven  bool        // a leak was, and no test passed nor was the tunnel replaced since
}

// leakSetting is what a leak test is about.
type leakSetting struct {
	leakConditions
	cfg         Config
	status      Status
	rulesFailed bool
}

func newLeakTester(mu sync.Locker, settingLocked func() leakSetting, probes leakProbes) leakTester {
	return leakTester{mu: mu, settingLocked: settingLocked, probes: probes, slot: make(chan struct{}, 1)}
}

// dropLocked forgets the result: the rules or the tunnel that it was about have
// changed.
func (t *leakTester) dropLocked() { t.result = nil }

// tunnelGoneLocked also forgets that a leak was proven: it was about the tunnel
// that is not there any more.
func (t *leakTester) tunnelGoneLocked() { t.result, t.proven = nil, false }

// accountGoneLocked forgets the last verdict, that belongs to the account.
func (t *leakTester) accountGoneLocked() { t.last = nil }

// running reports whether a test is running now. It needs no lock.
func (t *leakTester) running() bool { return len(t.slot) > 0 }

// retestLocked makes a test in the background, once the running one is over. One
// that waits already will see the latest state.
func (t *leakTester) retestLocked(ctx context.Context, background func(func())) {
	if t.waiting {
		return
	}
	t.waiting = true
	background(func() {
		ready := t.takeSlot(ctx)
		t.mu.Lock()
		t.waiting = false
		t.mu.Unlock()
		if ready {
			defer t.freeSlot()
			t.run(ctx, t.probes)
		}
	})
}

// test waits for the running test, if any, then makes one.
func (t *leakTester) test(ctx context.Context, probes leakProbes) {
	if t.takeSlot(ctx) {
		defer t.freeSlot()
		t.run(ctx, probes)
	}
}

// takeSlot waits for the running test, if any. False: ctx ended first.
func (t *leakTester) takeSlot(ctx context.Context) bool {
	select {
	case t.slot <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (t *leakTester) freeSlot() { <-t.slot }

// run is one test, with the slot taken.
func (t *leakTester) run(ctx context.Context, probes leakProbes) {
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	t.mu.Lock()
	at := t.settingLocked()
	t.mu.Unlock()
	cfg, status, cond := at.cfg, at.status, at.leakConditions

	res := LeakResult{At: time.Now()}
	var app *App
	for _, a := range probes.apps(cfg) {
		if a.Missing {
			continue // its user cannot be checked now
		}
		if app == nil || (a.Running && !app.Running) {
			app = &a
		}
	}
	if app == nil {
		res.Error = "No app to test"
		t.keep(cond, res)
		return
	}
	res.App = app.Title
	if !cond.connected && !cond.killSwitch {
		// The apps use the home connection until the tunnel is routed: not a
		// leak, and nothing to ask as the app. Another test follows.
		res.Error = "You can test when the VPN is connected."
		t.keep(cond, res)
		return
	}

	// Not without the tunnel nor the kill switch, whatever runs above: the app's question would
	// itself go out through the home connection.
	askResolver := cond.connected || cond.killSwitch
	seen := leakAnswers{leakConditions: cond, vpnIP: parseAddr(status.PublicIP)}
	var wg sync.WaitGroup
	if dns := parseAddr(status.DNS); cond.connected && dns.IsValid() {
		seen.sharedDNS = cfg.asksFile() && isPublic(dns)
		wg.Go(func() { seen.expected = probes.expected(ctx, dns) })
	}
	home := probes.home(ctx, askResolver) // root: the NAS's normal route
	wg.Wait()
	seen.homeIP, seen.homeResolver = parseAddr(home.IP), parseAddr(home.Resolver)
	if !t.stillValid(cond) {
		return // the tunnel may be gone: do not ask as the app
	}
	p, err := probes.app(ctx, *app, askResolver)
	if caller.Err() != nil {
		return // the window was closed, or App VPN stops: this says nothing
	}
	if err != nil {
		res.Error = "The test could not run"
		t.keep(cond, res)
		return
	}
	res.IP, res.Country, res.DNS, res.IPv6 = p.IP, p.Country, p.DNS, p.IPv6
	res.judge(seen, parseAddr(p.Resolver))
	t.keep(cond, res)
}

func (t *leakTester) stillValid(c leakConditions) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return c == t.settingLocked().leakConditions
}

// keep keeps the result, unless the connection or the options changed since
// the test started, or it passed while the rules failed: another test follows.
func (t *leakTester) keep(c leakConditions, r LeakResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now := t.settingLocked(); c != now.leakConditions || r.NoLeak && now.rulesFailed {
		return
	}
	t.result = &r
	if r.Error != "" {
		return
	}
	verdict := r.verdict()
	if c.connected { // otherwise it says nothing about a VPN
		t.last = &LastLeak{At: r.At, App: r.App, Verdict: verdict}
	}
	switch verdict {
	case verdictLeak:
		t.proven = true
	case verdictNoLeak, verdictBlocked:
		t.proven = false
	}
}
