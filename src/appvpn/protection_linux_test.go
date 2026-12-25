package appvpn

import (
	"context"
	"errors"
	"testing"
	"time"
)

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
		m.leaks.test(context.Background(), probes)
	}
	unsure := goodProbes()
	unsure.app = func(context.Context, App, bool) (ProbeResult, error) { return ProbeResult{}, nil }

	m := connectedManager(t, oneApp())
	locked(m, func() { m.applyRulesLocked() })
	leak(m)
	expectProtection(t, "leak found", m, protectionExposed)
	m.leaks.test(context.Background(), unsure)
	expectProtection(t, "then a test that proves nothing", m, protectionExposed)
	locked(m, func() { m.leaks.result = nil }) // as after a change of the options
	expectProtection(t, "before the next test", m, protectionExposed)
	m.leaks.test(context.Background(), goodProbes())
	expectProtection(t, "then a test that passes", m, protectionProtected)

	m, _ = connected(t, oneApp())
	m.publicIP = func(context.Context) string { return testVPN }
	locked(m, func() { m.status.PublicIP = testVPN })
	leak(m)
	expectProtection(t, "leak found again", m, protectionExposed)
	round(m) // a new tunnel
	expectProtection(t, "new tunnel", m, protectionProtected)
}
