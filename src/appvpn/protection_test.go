//go:build linux

package appvpn

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTheProtectionIsNeverSaidWithoutBeingCertain(t *testing.T) {
	ok := protectionFacts{state: StateConnected, killSwitch: true, rules: true, apps: 1, users: 1}
	with := func(change func(*protectionFacts)) protectionFacts {
		f := ok
		change(&f)
		return f
	}
	state := func(s string, killSwitch bool) protectionFacts {
		return with(func(f *protectionFacts) { f.state, f.killSwitch = s, killSwitch })
	}
	leaking := func(s string, killSwitch bool) protectionFacts {
		f := state(s, killSwitch)
		f.leaking = true
		return f
	}
	for _, c := range []struct {
		name         string
		facts        protectionFacts
		overall, app string // app: one that is chosen and runs
	}{
		{"connected", ok, "protected", "protected"},
		{"connected, kill switch off", state(StateConnected, false), "protected", "protected"},
		{"error, kill switch on", state(StateError, true), "blocked", "blocked"},
		{"error, kill switch off", state(StateError, false), "exposed", "exposed"},
		{"disconnected, kill switch on", state(StateDisconnected, true), "blocked", "blocked"},
		{"connecting, kill switch on", state(StateConnecting, true), "connecting", "blocked"},
		{"connecting, kill switch off", state(StateConnecting, false), "exposed", "exposed"},
		{"connected, leak proven", leaking(StateConnected, true), "exposed", "exposed"},
		{"connecting, leak proven", leaking(StateConnecting, true), "exposed", "exposed"},
		{"error, leak proven", leaking(StateError, true), "exposed", "exposed"},
		{"connected, rules failed", with(func(f *protectionFacts) { f.rules = false }), "unknown", "unknown"},
		{"rules failed and a leak", with(func(f *protectionFacts) { f.rules, f.leaking = false, true }), "unknown", "unknown"},
		{"no app", with(func(f *protectionFacts) { f.apps, f.users = 0, 0 }), "none", ""},
		{"no app, rules failed", with(func(f *protectionFacts) { f.apps, f.users, f.rules = 0, 0, false }), "unknown", ""},
		{"signed out, rules not removed", with(func(f *protectionFacts) { f.state, f.apps, f.signedOut, f.rules = StateDisconnected, 0, true, false }), "unknown", "unknown"},
		{"apps without a known user", with(func(f *protectionFacts) { f.users = 0 }), "unknown", ""},
	} {
		if got := c.facts.overall(); got != c.overall {
			t.Errorf("%s: %s, want %s", c.name, got, c.overall)
		}
		if c.app == "" {
			continue
		}
		app := func(change func(*AppView)) string {
			a := AppView{App: App{UID: 21001, Running: true}, Selected: true}
			change(&a)
			return c.facts.app(a)
		}
		for kind, got := range map[string][2]string{
			"running":            {app(func(*AppView) {}), c.app},
			"missing":            {app(func(a *AppView) { a.Missing, a.Running = true, false }), c.app},
			"recovered":          {app(func(a *AppView) { a.Selected, a.Recovered, a.Running = false, true, false }), c.app},
			"stopped":            {app(func(a *AppView) { a.Running = false }), "stopped"},
			"not chosen":         {app(func(a *AppView) { a.Selected = false }), "off"},
			"Docker":             {app(func(a *AppView) { a.Docker = true }), "unsupported"},
			"without known user": {app(func(a *AppView) { a.UID, a.Missing = 0, true }), "unknown"},
		} {
			if got[0] != got[1] {
				t.Errorf("%s, %s app: %s, want %s", c.name, kind, got[0], got[1])
			}
		}
	}
}

func TestSignedOutNoAppIsSaidBlocked(t *testing.T) {
	f := protectionFacts{state: StateDisconnected, killSwitch: true, rules: true, signedOut: true}
	if got := f.overall(); got != protectionNone {
		t.Errorf("overall: %s", got)
	}
	for kind, c := range map[string]struct {
		app  AppView
		want string
	}{
		"running":   {AppView{App: App{UID: 21001, Running: true}, Selected: true}, protectionOff},
		"stopped":   {AppView{App: App{UID: 21001}, Selected: true}, protectionOff},
		"missing":   {AppView{App: App{Missing: true}, Selected: true}, protectionOff},
		"recovered": {AppView{App: App{UID: 21001, Running: true}, Recovered: true}, protectionOff},
		"Docker":    {AppView{App: App{UID: 21001, Docker: true}, Selected: true}, protectionUnsupported},
	} {
		if got := f.app(c.app); got != c.want {
			t.Errorf("%s: %s, want %s", kind, got, c.want)
		}
	}
}

func expectProtection(t *testing.T, when string, m *Manager, want string) {
	t.Helper()
	v := m.View()
	if v.Protection != want {
		t.Errorf("%s: protection %s, want %s", when, v.Protection, want)
	}
	if v.Protection == protectionUnknown {
		for _, a := range v.Apps {
			if a.Protection == protectionProtected {
				t.Errorf("%s: %s is said protected", when, a.Name)
			}
		}
	}
}

func TestTheProtectionFollowsTheRulesAndTheSettings(t *testing.T) {
	m, net := connected(t, oneApp())
	expectProtection(t, "connected", m, protectionProtected)
	net.change(func() { net.fail = errors.New("locked") })
	m.tick(time.Now(), true)
	expectProtection(t, "rules failed", m, protectionUnknown)
	net.change(func() { net.fail = nil })
	m.tick(time.Now(), false)
	expectProtection(t, "rules back", m, protectionProtected)
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	expectProtection(t, "signed out", m, protectionNone)
	if a := m.View().Apps; len(a) != 1 || !a[0].Selected || a[0].Protection != protectionOff {
		t.Errorf("signed out: apps %+v", a)
	}

	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	lost, _ := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	expectProtection(t, "unreadable settings", lost, protectionUnknown)
}

func TestAProvenLeakIsExposedUntilATestPassesOrTheTunnelIsReplaced(t *testing.T) {
	leak := func(m *Manager) {
		probes := goodProbes()
		probes.app = func(context.Context, App, bool) (ProbeResult, error) {
			return ProbeResult{IP: testHome, DNS: true, Resolver: testVPN}, nil
		}
		m.leakTest(context.Background(), probes)
	}
	unsure := goodProbes()
	unsure.app = func(context.Context, App, bool) (ProbeResult, error) { return ProbeResult{}, nil }

	m := connectedManager(t, oneApp())
	m.applyRulesLocked()
	leak(m)
	expectProtection(t, "leak found", m, protectionExposed)
	m.leakTest(context.Background(), unsure)
	expectProtection(t, "then a test that proves nothing", m, protectionExposed)
	m.leak = nil // as after a change of the options
	expectProtection(t, "before the next test", m, protectionExposed)
	m.leakTest(context.Background(), goodProbes())
	expectProtection(t, "then a test that passes", m, protectionProtected)

	m, _ = connected(t, oneApp())
	m.publicIP = func(context.Context) string { return testVPN }
	m.status.PublicIP = testVPN
	leak(m)
	expectProtection(t, "leak found again", m, protectionExposed)
	round(m) // a new tunnel
	expectProtection(t, "new tunnel", m, protectionProtected)
}
