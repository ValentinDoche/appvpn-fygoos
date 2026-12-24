//go:build linux

package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeNetwork records the operations in order and touches nothing.
type fakeNetwork struct {
	mu      sync.Mutex
	calls   []string
	fail    error // returned by apply and removeRules
	uids    []int // users of the rules in place
	uidsErr error // these can't be read
	state   tunnelState

	routed bool // the tables of the apps lead to the tunnel
	reads  int  // of these routes
	// Failures on demand of the operations of the same name.
	repairErr, upErr, routeErr, stateErr, routedErr error

	servers []TunnelConfig  // the provider's answer, best first
	silent  map[string]bool // servers that never answer the handshake

	providerErr error
}

func (f *fakeNetwork) record(format string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
	return f.fail
}

func (f *fakeNetwork) apply(fr firewallRules) error {
	call := fmt.Sprintf("apply %v kill switch %v tunnel %v", fr.uids, fr.killSwitch, fr.dns.IsValid())
	if fr.open != (openPort{}) {
		call += fmt.Sprintf(" port %d tcp %v udp %v", fr.open.port, fr.open.tcp, fr.open.udp)
	}
	return f.record("%s", call)
}
func (f *fakeNetwork) removeRules() error       { return f.record("remove rules") }
func (f *fakeNetwork) ruleUIDs() ([]int, error) { return f.uids, f.uidsErr }
func (f *fakeNetwork) blockInPlace(uids []int) (bool, error) {
	return !slices.ContainsFunc(uids, func(uid int) bool { return !slices.Contains(f.uids, uid) }), f.uidsErr
}
func (f *fakeNetwork) raiseJumps() error { return f.record("jumps first") }
func (f *fakeNetwork) tunnelDown() {
	f.record("tunnel down")
	f.change(func() { f.state, f.routed = tunnelState{}, false })
}
func (f *fakeNetwork) tunnelUp(tc TunnelConfig) error {
	f.record("tunnel up %s", tc.Server)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upErr == nil {
		f.state, f.routed = tunnelState{exists: true, up: true}, false
		if !f.silent[tc.Server] {
			f.state.handshake = time.Now()
		}
	}
	return f.upErr
}
func (f *fakeNetwork) close() {}
func (f *fakeNetwork) clear() {}
func (f *fakeNetwork) routeTunnel(TunnelConfig) error {
	f.record("route")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routed = f.routeErr == nil
	return f.routeErr
}
func (f *fakeNetwork) tunnelState() (tunnelState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, f.stateErr
}
func (f *fakeNetwork) tunnelRouted() (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.routed, f.routedErr
}
func (f *fakeNetwork) repairTunnel(TunnelConfig) error {
	f.record("repair")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.repairErr == nil {
		f.state.up, f.routed = true, true
	}
	return f.repairErr
}

// change does what another program or the VPN server does to the tunnel.
func (f *fakeNetwork) change(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

// take returns the operations since the last call.
func (f *fakeNetwork) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

// fakeProvider accepts any credentials; asking it for a server is the first
// step of a connection.
type fakeProvider struct{ net *fakeNetwork }

func (fakeProvider) Verify(context.Context, Credentials) error    { return nil }
func (fakeProvider) Countries(context.Context) ([]Country, error) { return nil, nil }
func (p fakeProvider) Tunnels(_ context.Context, _ Credentials, _ Location, failed []string) ([]TunnelConfig, error) {
	p.net.record("ask provider")
	p.net.mu.Lock()
	defer p.net.mu.Unlock()
	if p.net.providerErr != nil {
		return nil, p.net.providerErr
	}
	list := orderCandidates(p.net.servers, failed)
	return list[:min(len(list), maxCandidates)], nil
}

const (
	blocked = "apply [21001] kill switch true tunnel false"
	inPlace = "apply [21001] kill switch true tunnel true"
)

// oneApp is signed in with one app, not readable: its last known user is used.
func oneApp() Config {
	cfg := defaultConfig()
	cfg.Provider, cfg.Token = ProviderNordVPN, "test"
	cfg.Apps, cfg.AppUIDs = []string{"mine"}, map[string]int{"mine": 21001}
	return cfg
}

func fakeManager(t *testing.T, cfg Config) (*Manager, *fakeNetwork) {
	t.Helper()
	dir := t.TempDir()
	if err := cfg.save(dir); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	if err != nil {
		t.Fatal(err)
	}
	return m, withFakes(t, m)
}

func withFakes(t *testing.T, m *Manager) *fakeNetwork {
	net := &fakeNetwork{servers: []TunnelConfig{{Server: "one", DNS: netip.MustParseAddr("10.2.0.1")}}}
	m.net = net
	m.publicIP = func(context.Context) string { return "203.0.113.7" }
	m.probes = goodProbes()
	m.providers = map[string]Provider{ProviderNordVPN: fakeProvider{net}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	t.Cleanup(func() { m.cancel(); m.wg.Wait() })
	return net
}

func expectCalls(t *testing.T, when string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", when, strings.Join(got, ", "), strings.Join(want, ", "))
	}
}

func TestTheAppsAreBlockedBeforeTheTunnelStarts(t *testing.T) {
	cfg := oneApp()
	cfg.Provider, cfg.Token = "", ""
	m, net := fakeManager(t, cfg)
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	expectCalls(t, "sign-in", net.take(), blocked, "ask provider", "tunnel up one", "route", inPlace)
}

func TestSigningInAgainAfterASignOutBlocksTheAppsFirst(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	m.connect()
	m.wg.Wait()
	expectCalls(t, "connect alone", net.take(), blocked, "ask provider", "tunnel up one", "route", inPlace)
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, "sign-out", net.take(), "remove rules", "tunnel down")
	if m.uids != nil {
		t.Errorf("uids = %v after the sign-out", m.uids)
	}
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	expectCalls(t, "sign-in", net.take(), blocked, "ask provider", "tunnel up one", "route", inPlace)
}

func TestAReconnectionDoesNotApplyRulesAlreadyInPlace(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	m.applyRulesLocked()
	net.take()
	m.connect()
	m.wg.Wait()
	if calls := net.take(); len(calls) == 0 || calls[0] != "ask provider" {
		t.Errorf("calls = %q", calls)
	}
}

func TestAStopBlocksTheAppsThenRemovesTheTunnel(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	m.Stop()
	expectCalls(t, "stop", net.take(), blocked, "tunnel down")

	net.fail = errors.New("locked")
	if err := takeDown(net, oneApp(), false); err == nil {
		t.Error("a stop that could not block the apps is not reported")
	}
	expectCalls(t, "failed stop", net.take(), blocked, "tunnel down")
}

func TestAStopWithoutTheKillSwitchRemovesTheRules(t *testing.T) {
	cfg := oneApp()
	cfg.KillSwitch = false
	m, net := fakeManager(t, cfg)
	m.Stop()
	expectCalls(t, "stop", net.take(), "remove rules", "tunnel down")
}

func TestAStopNeverReplacesTheRulesByNoneWhenNoUserIsKnown(t *testing.T) {
	cfg := oneApp()
	cfg.AppUIDs = nil
	m, net := fakeManager(t, cfg)
	m.Stop()
	expectCalls(t, "stop", net.take(), "tunnel down")
}

func TestAFailedApplyIsReportedAndRetriedAtTheNextSample(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	net.fail = errors.New("locked")
	m.mu.Lock()
	m.applyRulesLocked()
	m.mu.Unlock()
	if !m.View().RulesFailed {
		t.Error("the state hides the failure")
	}
	net.take()
	net.fail = nil
	m.tick(time.Now(), false)
	expectCalls(t, "next sample", net.take(), blocked)
	if m.View().RulesFailed {
		t.Error("still failed after a successful apply")
	}
	m.tick(time.Now(), false)
	expectCalls(t, "sample with the rules in place", net.take())
	m.tick(time.Now(), true)
	expectCalls(t, "30 s check", net.take(), blocked)
}

func TestAChangeThatCannotBeAppliedIsSavedAndAnswersAnError(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	net.fail = errors.New("locked")
	on := true
	if err := m.SetOptions(&on, nil); !errors.Is(err, ErrRulesFailed) {
		t.Errorf("options: err = %v", err)
	}
	if err := m.SetApp("mine", false); !errors.Is(err, ErrRulesFailed) {
		t.Errorf("app: err = %v", err)
	}
	if cfg, err := loadConfig(m.opts.StateDir); err != nil || len(cfg.Apps) != 0 {
		t.Errorf("saved apps = %v, err %v", cfg.Apps, err)
	}
}

func TestRulesLeftBySigningOutAreRemovedLater(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	net.fail = errors.New("locked")
	if err := m.SignOut(); !errors.Is(err, ErrRulesRemain) {
		t.Errorf("err = %v, want ErrRulesRemain", err)
	}
	if m.View().SignedIn {
		t.Error("still signed in")
	}
	net.take()
	net.fail = nil
	m.tick(time.Now(), false)
	expectCalls(t, "next sample", net.take(), "remove rules")
	m.tick(time.Now(), true)
	expectCalls(t, "nothing left to remove", net.take())
}

func TestTheUsersFoundInTheRulesStayBlockedAfterTheSettingsAreLost(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	if !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("err = %v", err)
	}
	net := withFakes(t, m)
	net.uids = []int{21001}
	m.tick(time.Now(), true)
	expectCalls(t, "signed out, settings lost", net.take())

	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	if calls := net.take(); len(calls) == 0 || calls[0] != blocked {
		t.Errorf("sign-in: calls = %q, want %q first", calls, blocked)
	}
	// Still true after a restart, and while App VPN is stopped.
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := takeDown(net, cfg, false); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, "stop", net.take(), blocked, "tunnel down")

	if err := m.SignOut(); err != nil || len(m.cfg.uidList()) != 0 {
		t.Errorf("sign-out: users %v still blocked, err %v", m.cfg.uidList(), err)
	}
}

func TestARecoveredUserFollowsItsAppOnceTheUserDecides(t *testing.T) {
	cfg := oneApp()
	cfg.RecoveredUIDs = []int{21002, 21003}
	if got := cfg.withoutRecovered(21002).uidList(); !slices.Equal(got, []int{21001, 21003}) {
		t.Errorf("users = %v", got)
	}
	if len(cfg.RecoveredUIDs) != 2 || cfg.RecoveredUIDs[0] != 21002 {
		t.Errorf("the original config changed: %v", cfg.RecoveredUIDs)
	}
}

func TestSigningOutThatCannotBeSavedKeepsTheRules(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	m, _ := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	net := withFakes(t, m)
	m.opts.StateDir = dir + "/missing"
	if err := m.SignOut(); err == nil {
		t.Error("no error though the settings cannot be saved")
	}
	if !m.lost {
		t.Error("the lost settings are taken for read ones")
	}
	expectCalls(t, "failed sign-out", net.take())
}

func TestTheRulesKeepTheDNSOfTheTunnelInPlaceDuringAReconnection(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	m.connect()
	m.wg.Wait()
	m.status = Status{State: StateConnecting} // the old tunnel is still there
	net.take()
	m.tick(time.Now(), true)
	expectCalls(t, "30 s check", net.take(), inPlace)
	m.tunnelDownLocked()
	net.take()
	m.tick(time.Now(), true)
	expectCalls(t, "30 s check without a tunnel", net.take(), blocked)
}

// connected is a manager with its tunnel in place; the calls start after it.
func connected(t *testing.T, cfg Config) (*Manager, *fakeNetwork) {
	t.Helper()
	m, net := fakeManager(t, cfg)
	m.connect()
	m.wg.Wait()
	if m.status.State != StateConnected {
		t.Fatalf("state = %+v", m.status)
	}
	net.take()
	return m, net
}

func expectState(t *testing.T, when string, m *Manager, want string) {
	t.Helper()
	if got := m.View().Status; got.State != want {
		t.Errorf("%s: status = %+v, want %s", when, got, want)
	}
}

func TestALostTunnelRouteIsPutBackAtTheNextCheck(t *testing.T) {
	m, net := connected(t, oneApp())
	now := time.Now()
	net.change(func() { net.routed = false })
	if m.tick(now, false) {
		t.Error("reconnects before the check")
	}
	expectCalls(t, "sample", net.take())
	if m.tick(now, true) {
		t.Error("reconnects though the repair worked")
	}
	expectCalls(t, "30 s check", net.take(), inPlace, "repair")
	expectState(t, "no handshake since the repair", m, StateConnecting)

	m.tick(now.Add(2*time.Second), false)
	expectState(t, "still none", m, StateConnecting)
	net.change(func() { net.state.handshake = net.state.handshake.Add(time.Second) })
	if m.tick(now.Add(4*time.Second), false) {
		t.Error("reconnects though the server answers")
	}
	expectState(t, "new handshake", m, StateConnected)
	expectCalls(t, "after the repair", net.take())
}

func TestAnInterfaceSetDownIsRepairedAtTheNextSample(t *testing.T) {
	m, net := connected(t, oneApp())
	net.change(func() { net.state.up, net.routed = false, false })
	if m.tick(time.Now(), false) {
		t.Error("reconnects though the repair worked")
	}
	expectCalls(t, "sample", net.take(), "repair")
	expectState(t, "repaired", m, StateConnecting)
}

func TestATunnelThatCannotBeRepairedReconnects(t *testing.T) {
	now := time.Now().Add(stableAfter + time.Second) // sooner, it waits its turn
	t.Run("the repair fails", func(t *testing.T) {
		m, net := connected(t, oneApp())
		net.change(func() { net.state.up, net.repairErr = false, errors.New("no such device") })
		if !m.tick(now, false) {
			t.Error("no reconnection")
		}
	})
	t.Run("the interface is gone", func(t *testing.T) {
		m, net := connected(t, oneApp())
		net.change(func() { net.state = tunnelState{} })
		if !m.tick(now, false) {
			t.Error("no reconnection")
		}
		expectCalls(t, "interface gone", net.take())
	})
	t.Run("the server does not answer after the repair", func(t *testing.T) {
		m, net := connected(t, oneApp())
		for s := time.Duration(0); s <= handshakeWait; s += sampleEvery {
			net.change(func() { net.state.up = false }) // again and again
			if m.tick(now.Add(s), false) {
				t.Fatalf("reconnects after %s", s)
			}
		}
		net.change(func() { net.state.up = false })
		if !m.tick(now.Add(handshakeWait+time.Second), false) {
			t.Error("no reconnection though it is still broken")
		}
	})
	t.Run("the interface stays up without an answer after the repair", func(t *testing.T) {
		m, net := connected(t, oneApp())
		net.change(func() { net.state.up = false })
		if m.tick(now, false) {
			t.Error("reconnects before the repair")
		}
		if m.tick(now.Add(handshakeWait), false) || !m.tick(now.Add(handshakeWait+time.Second), false) {
			t.Error("the server does not have its 15 s, or more")
		}
	})
}

func TestATunnelThatKeepsFailingAsksTheProviderAFewTimesOnly(t *testing.T) {
	for name, breakIt := range map[string]func(*fakeNetwork){
		"interface deleted again and again":  func(n *fakeNetwork) { n.state = tunnelState{} },
		"interface set down again and again": func(n *fakeNetwork) { n.state.up = false },
		"interface down, the repair fails":   func(n *fakeNetwork) { n.state.up, n.repairErr = false, errors.New("busy") },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, net := fakeManager(t, oneApp())
				m.connect()
				m.wg.Go(func() { m.monitor(m.ctx) })
				sawError := false
				for range 600 {
					time.Sleep(time.Second)
					net.change(func() {
						if net.state.exists {
							breakIt(net)
						}
					})
					sawError = sawError || m.View().Status.State == StateError
				}
				rounds := 0
				for _, c := range net.take() {
					if c == "ask provider" {
						rounds++
					}
					if c == "remove rules" {
						t.Error("the rules were removed")
					}
				}
				if rounds < 3 || rounds > 6 {
					t.Errorf("%d provider rounds in 10 minutes", rounds)
				}
				if !sawError {
					t.Error("the failure is never shown")
				}
			})
		})
	}
}

func TestATunnelThatCannotBeCheckedIsKeptUntilItsHandshakeIsTooOld(t *testing.T) {
	var out strings.Builder
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	for name, fail := range map[string]func(*fakeNetwork){
		"state":  func(n *fakeNetwork) { n.state, n.stateErr = tunnelState{}, errors.New("netlink") },
		"routes": func(n *fakeNetwork) { n.routed, n.routedErr = false, errors.New("ip failed") },
	} {
		out.Reset()
		m, net := connected(t, oneApp())
		now := time.Now()
		net.change(func() { fail(net) })
		for range 3 {
			if m.tick(now, true) {
				t.Errorf("%s: reconnects", name)
			}
		}
		expectCalls(t, name, net.take(), inPlace, inPlace, inPlace) // no repair
		expectState(t, name, m, StateConnected)
		if n := strings.Count(out.String(), "cannot check it"); n != 1 {
			t.Errorf("%s: logged %d times", name, n)
		}
		if !m.tick(now.Add(handshakeMaxAge+time.Second), true) {
			t.Errorf("%s: a silent tunnel is kept", name)
		}
	}
}

func TestATunnelThatCannotBeSetUpIsRemovedAndRetriedLater(t *testing.T) {
	for _, c := range []struct {
		name string
		fail func(*fakeNetwork)
		want []string
	}{
		{"interface", func(n *fakeNetwork) { n.upErr = errors.New("no WireGuard") },
			[]string{blocked, "ask provider", "tunnel up one", "tunnel down", blocked}},
		{"routes", func(n *fakeNetwork) { n.routeErr = errors.New("network is down") },
			[]string{blocked, "ask provider", "tunnel up one", "route", "tunnel down", blocked}},
	} {
		m, net := fakeManager(t, oneApp())
		net.servers = append(net.servers, TunnelConfig{Server: "two"}) // not the server's fault: not tried
		c.fail(net)
		round(m)
		expectCalls(t, c.name, net.take(), c.want...)
		if st := m.View().Status; st.State != StateError || st.RetryAt.IsZero() {
			t.Errorf("%s: status = %+v", c.name, st)
		}
	}
}

func TestAWorkingTunnelIsKeptWhenNoOtherServerCanBeFound(t *testing.T) {
	for name, act := range map[string]func(*Manager) error{
		"reconnection": func(m *Manager) error { return m.Reconnect(context.Background()) },
		"location":     func(m *Manager) error { return m.SetLocation(context.Background(), Location{Country: "CH"}) },
	} {
		m, net := connected(t, oneApp())
		net.providerErr = ErrProviderDown
		err := act(m)
		if !errors.Is(err, ErrTunnelKept) || !errors.Is(err, ErrProviderDown) {
			t.Errorf("%s: err = %v", name, err)
		}
		if text := actionMessage(err, oneApp()); text != "The request to NordVPN failed. Your current connection is kept." {
			t.Errorf("%s: message %q", name, text)
		}
		m.wg.Wait()
		expectCalls(t, name, net.take(), "ask provider")
		expectState(t, name, m, StateConnected)
		if st := m.View().Status; st.Server != "one" || st.PublicIP == "" || m.leak == nil {
			t.Errorf("%s: status = %+v, leak test %v", name, st, m.leak)
		}
		net.change(func() { net.state.up = false })
		m.tick(time.Now(), false)
		expectCalls(t, name+", then a repair", net.take(), "repair")
	}
}

// slowProvider answers once released, as an API that takes its time.
type slowProvider struct {
	fakeProvider
	release chan struct{}
}

func (p slowProvider) Tunnels(ctx context.Context, c Credentials, l Location, failed []string) ([]TunnelConfig, error) {
	select {
	case <-p.release:
		return p.fakeProvider.Tunnels(ctx, c, l, failed)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestAClosedWindowEndsTheWaitButNotTheAttempt(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	for name, c := range map[string]struct {
		body   string
		action func(api, *http.Request, json.RawMessage) error
	}{
		"reconnection": {`{}`, api.reconnect},
		"location":     {`{"country":"CH"}`, api.location},
	} {
		synctest.Test(t, func(t *testing.T) {
			m, net := connected(t, oneApp())
			release := make(chan struct{})
			m.providers[ProviderNordVPN] = slowProvider{fakeProvider{net}, release}
			ctx, closeWindow := context.WithCancel(context.Background())
			answered := make(chan struct{})
			go func() {
				defer close(answered)
				r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body)).WithContext(ctx)
				a := api{m: m}
				a.change(func(r *http.Request, body json.RawMessage) error { return c.action(a, r, body) })(httptest.NewRecorder(), r)
			}()
			synctest.Wait()
			select {
			case <-answered:
				t.Errorf("%s: answered before the provider", name)
			default:
			}
			closeWindow()
			synctest.Wait()
			select {
			case <-answered:
			default:
				t.Errorf("%s: still waiting for the provider", name)
			}
			expectCalls(t, name+", window closed", net.take())
			close(release)
			m.wg.Wait()
			<-answered
			expectCalls(t, name+", then", net.take(), "ask provider", "tunnel up one", "route", inPlace)
			expectState(t, name, m, StateConnected)
			if name == "location" && m.config().Country != "CH" {
				t.Error("the location is not saved")
			}
		})
	}
	if strings.Contains(logged.String(), "action:") {
		t.Errorf("a closed window is logged as a failure:\n%s", logged.String())
	}
}

func TestATunnelLostWhileTheProviderIsSlowIsNotSaidConnected(t *testing.T) {
	const home, routed = "apply [21001] kill switch false tunnel false", "apply [21001] kill switch false tunnel true"
	for name, c := range map[string]struct {
		lose        func(*fakeNetwork)
		state       string
		reads       int      // of the routes, in 20 samples
		afterFailed []string // operations of the next sample, when no server was found
	}{
		"kept":              {func(*fakeNetwork) {}, StateConnected, 20, nil},
		"unreadable":        {func(n *fakeNetwork) { n.stateErr = errors.New("netlink") }, StateConnected, 0, nil},
		"unreadable routes": {func(n *fakeNetwork) { n.routedErr = errors.New("ip failed") }, StateConnected, 20, nil},
		"gone":              {func(n *fakeNetwork) { n.state = tunnelState{} }, StateConnecting, 0, []string{"tunnel down", ""}},
		"down":              {func(n *fakeNetwork) { n.state.up = false }, StateConnecting, 0, []string{"repair"}},
		"routes lost":       {func(n *fakeNetwork) { n.routed = false }, StateConnecting, 1, nil},
	} {
		for _, killSwitch := range []bool{true, false} {
			for _, found := range []bool{true, false} {
				when := fmt.Sprintf("%s, kill switch %v, server found %v", name, killSwitch, found)
				t.Run(when, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						cfg := oneApp()
						cfg.KillSwitch = killSwitch
						m, net := connected(t, cfg)
						release := make(chan struct{})
						m.providers[ProviderNordVPN] = slowProvider{fakeProvider{net}, release}
						answer := make(chan error, 1)
						go func() { answer <- m.Reconnect(context.Background()) }()
						synctest.Wait()

						net.change(func() { c.lose(net); net.reads = 0 })
						gen, tunnel := m.gen, m.tunnel
						for range 20 {
							if m.tick(time.Now(), false) {
								t.Errorf("%s: another reconnection", when)
							}
						}
						expectState(t, when, m, c.state)
						protection := map[bool]string{true: protectionConnecting, false: protectionExposed}[killSwitch]
						if c.state == StateConnected {
							protection = protectionProtected
						}
						expectProtection(t, when, m, protection)
						if v := m.View(); (v.Leak == nil) != (c.state == StateConnecting) {
							t.Errorf("%s: leak test %+v", when, v.Leak)
						}
						expectCalls(t, when, net.take())
						if net.reads != c.reads {
							t.Errorf("%s: routes read %d times", when, net.reads)
						}
						if m.gen != gen || m.tunnel != tunnel || m.tunnel.lost || m.cancelAttempt == nil {
							t.Errorf("%s: the attempt or its tunnel changed", when)
						}

						net.change(func() {
							net.stateErr, net.routedErr = nil, nil
							if !found {
								net.providerErr = ErrProviderDown
							}
						})
						close(release)
						err, text := <-answer, ""
						if !found {
							text = "The request to NordVPN failed. Check the internet connection of your NAS."
							if c.state == StateConnected {
								text = "The request to NordVPN failed. Your current connection is kept."
							}
						}
						if (err == nil) != found || err != nil && actionMessage(err, cfg) != text {
							t.Errorf("%s: err = %v, want %q", when, err, text)
						}
						m.wg.Wait()
						down, up := blocked, inPlace
						if !killSwitch {
							down, up = home, routed
						}
						if found {
							want := []string{"ask provider", "tunnel up one", "route", up}
							if !killSwitch { // their own resolver meanwhile
								want = slices.Insert(want, 1, home)
							}
							expectCalls(t, when, net.take(), want...)
							expectState(t, when+", new tunnel", m, StateConnected)
							return
						}
						expectCalls(t, when, net.take(), "ask provider")
						m.tick(time.Now(), false)
						want := slices.Clone(c.afterFailed)
						if i := slices.Index(want, ""); i >= 0 {
							want[i] = down
						}
						expectCalls(t, when+", next sample", net.take(), want...)
						if name == "routes lost" {
							expectState(t, when+", before the repair", m, StateConnecting)
							m.tick(time.Now(), true)
							expectCalls(t, when+", 30 s check", net.take(), up, "repair")
						}
					})
				})
			}
		}
	}
}

func TestATunnelLostJustBeforeTheAnswerIsNotSaidKept(t *testing.T) {
	m, net := connected(t, oneApp())
	net.change(func() { net.state, net.providerErr = tunnelState{}, ErrNoServer })
	err := m.SetLocation(context.Background(), Location{Country: "CH"}) // no check of the monitor meanwhile
	if err == nil || errors.Is(err, ErrTunnelKept) || errorCode(err) != "no_server" {
		t.Errorf("err = %v", err)
	}
	expectState(t, "tunnel gone", m, StateConnecting)
	m.wg.Wait()
	expectCalls(t, "tunnel gone", net.take(), "ask provider")
}

func TestATunnelOfAnotherAccountOrThatIsLostIsNotKept(t *testing.T) {
	m, net := connected(t, oneApp())
	net.providerErr = ErrProviderDown
	if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "other"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	expectState(t, "sign-in with another token", m, StateError)

	m, net = connected(t, oneApp())
	net.change(func() { net.providerErr, net.state = ErrProviderDown, tunnelState{} })
	if !m.tick(time.Now().Add(stableAfter), false) {
		t.Fatal("no reconnection")
	}
	round(m)
	expectCalls(t, "lost tunnel", net.take(), "ask provider", "tunnel down", blocked)
	expectState(t, "lost tunnel", m, StateError)
}

func TestAChangeByTheUserStartsTheDelaysAgainEvenDuringAnAttempt(t *testing.T) {
	for name, act := range map[string]func(*Manager) error{
		"reconnection": func(m *Manager) error { return m.Reconnect(context.Background()) },
		"location":     func(m *Manager) error { return m.SetLocation(context.Background(), Location{Country: "CH"}) },
		"sign-in": func(m *Manager) error {
			return m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"})
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			m, net := silentManager(t, "one")
			for range 3 {
				round(m)
			}
			m.connect()
			time.Sleep(time.Second)
			net.change(func() { net.providerErr = ErrProviderDown })
			if err := act(m); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			m.wg.Wait()
			if st := m.View().Status; st.Attempt != 1 || time.Until(st.RetryAt) != 30*time.Second {
				t.Errorf("%s: status = %+v, next in %s", name, st, time.Until(st.RetryAt))
			}
		})
	}
}

// The HTTP server goes on after a panic: with the lock still held, App VPN would be
// alive but frozen.
func TestAnActionThatPanicsReleasesTheLock(t *testing.T) {
	for name, act := range map[string]func(*Manager) error{
		"reconnection": func(m *Manager) error { return m.Reconnect(context.Background()) },
		"location":     func(m *Manager) error { return m.SetLocation(context.Background(), Location{Country: "CH"}) },
		"sign-in": func(m *Manager) error {
			return m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"})
		},
	} {
		m, _ := fakeManager(t, oneApp())
		m.ctx = nil // the attempt can't start
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			act(m)
		}()
		if !m.mu.TryLock() {
			t.Errorf("%s: the lock is still held", name)
		}
	}
}

func TestNothingIsRepairedAfterASignOut(t *testing.T) {
	m, net := connected(t, oneApp())
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	net.take()
	if m.tick(time.Now(), true) {
		t.Error("reconnects")
	}
	expectCalls(t, "30 s check", net.take())
}

func TestOnlyAnOldHandshakeReconnectsNotAChangeOfTheClock(t *testing.T) {
	m, net := connected(t, oneApp())
	now := time.Now()
	net.change(func() { net.state.handshake = now.Add(-48 * time.Hour) }) // the clock was wrong
	if m.tick(now, true) {
		t.Error("reconnects on a new handshake with an old date")
	}
	if m.tick(now.Add(handshakeMaxAge), true) {
		t.Error("reconnects too early")
	}
	if !m.tick(now.Add(handshakeMaxAge+time.Second), false) {
		t.Error("keeps a silent tunnel")
	}
}

func TestOnlyTheDefaultRoutesOfTheTunnelCount(t *testing.T) {
	const out = `default dev appvpn0 table 5180 scope link
unreachable default table 5180 metric 4278198272
unreachable default table 5181 metric 4278198272
default dev tailscale0 table 52
default via 192.168.1.1 dev eth0 proto dhcp metric 100
`
	if got := tunnelTables(out); len(got) != 1 || got[0] != appsTable {
		t.Errorf("tables = %v", got)
	}
}

// waiting starts a connection to a server that does not answer yet, in a
// synctest bubble. The calls start after the interface is up.
func waiting(t *testing.T, cfg Config) (*Manager, *fakeNetwork) {
	t.Helper()
	m, net := fakeManager(t, cfg)
	net.silent = map[string]bool{"one": true}
	m.connect()
	time.Sleep(time.Second)
	synctest.Wait()
	if calls := net.take(); len(calls) == 0 || calls[len(calls)-1] != "tunnel up one" {
		t.Fatalf("calls = %q", calls)
	}
	return m, net
}

func TestTheStateIsConnectedAndTheTunnelRoutedOnlyAfterAHandshake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		time.Sleep(10 * time.Second)
		synctest.Wait()
		expectState(t, "no handshake", m, StateConnecting)
		if st := m.View().Status; st.Server != "one" || st.Attempt != 1 {
			t.Errorf("status = %+v", st)
		}
		expectCalls(t, "no handshake", net.take())

		net.change(func() { net.state.handshake = time.Now() })
		time.Sleep(handshakePoll)
		m.wg.Wait()
		expectCalls(t, "handshake", net.take(), "route", inPlace)
		expectState(t, "handshake", m, StateConnected)
		if st := m.View().Status; st.Attempt != 0 || st.PublicIP == "" {
			t.Errorf("status = %+v", st)
		}
	})
}

func TestAServerThatNeverAnswersIsNeverRouted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		start := time.Now().Add(-time.Second)
		m.wg.Wait()
		if d := time.Since(start); d != handshakeWait {
			t.Errorf("gave up after %s", d)
		}
		expectCalls(t, "no answer", net.take(), "tunnel down", blocked)
		expectState(t, "no answer", m, StateError)
	})
}

func TestTheRulesKeepTheTunnelsDNSWhileWaitingForTheHandshake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		if m.tick(time.Now(), true) {
			t.Error("reconnects during an attempt")
		}
		expectCalls(t, "30 s check", net.take(), inPlace) // and no repair
	})
}

func TestWithoutTheKillSwitchTheAppsKeepTheirOwnDNSUntilTheHandshake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := oneApp()
		cfg.KillSwitch = false
		m, net := connected(t, cfg)
		net.change(func() { net.silent = map[string]bool{"one": true} })
		m.connect()
		synctest.Wait()
		const home = "apply [21001] kill switch false tunnel false"
		expectCalls(t, "reconnection", net.take(), "ask provider", home, "tunnel up one")
		m.tick(time.Now(), true)
		expectCalls(t, "30 s check", net.take(), home)
	})
}

func TestSigningOutWhileWaitingForAHandshakeRoutesNothingAndLeavesNoTunnel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		net.change(func() { net.state.handshake = time.Now() }) // too late
		if err := m.SignOut(); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		time.Sleep(time.Minute)
		expectCalls(t, "sign-out", net.take(), "remove rules", "tunnel down")
		expectState(t, "sign-out", m, StateDisconnected)
	})
}

func TestAStopDoesNotWaitForTheHandshake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		start := time.Now()
		m.Stop()
		if d := time.Since(start); d != 0 {
			t.Errorf("the stop took %s", d)
		}
		expectCalls(t, "stop", net.take(), blocked, "tunnel down")
	})
}

func TestAChangeOfLocationReplacesTheAttemptThatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := waiting(t, oneApp())
		net.change(func() { net.servers = []TunnelConfig{{Server: "two"}} })
		if err := m.SetLocation(context.Background(), Location{Country: "ch"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		calls := net.take()
		if len(calls) != 4 || calls[1] != "tunnel up two" || calls[2] != "route" {
			t.Errorf("calls = %q", calls)
		}
		if st := m.View().Status; st.State != StateConnected || st.Server != "two" {
			t.Errorf("status = %+v", st)
		}
	})
}

// servers are the tunnels started, in order.
func servers(calls []string) string {
	var names []string
	for _, c := range calls {
		if name, ok := strings.CutPrefix(c, "tunnel up "); ok {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

// silentManager has servers that never answer.
func silentManager(t *testing.T, names ...string) (*Manager, *fakeNetwork) {
	t.Helper()
	m, net := fakeManager(t, oneApp())
	net.servers, net.silent = nil, map[string]bool{}
	for _, name := range names {
		net.servers = append(net.servers, TunnelConfig{Server: name, DNS: netip.MustParseAddr("10.2.0.1")})
		net.silent[name] = true
	}
	return m, net
}

// round is one attempt, until its result.
func round(m *Manager) {
	m.connect()
	m.wg.Wait()
}

func TestASilentServerIsReplacedByTheNextOneWithoutTouchingTheRules(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := silentManager(t, "one", "two", "three")
		net.silent["three"] = false
		start := time.Now()
		round(m)
		expectCalls(t, "connect", net.take(), blocked, "ask provider",
			"tunnel up one", "tunnel up two", "tunnel up three", "route", inPlace)
		if d := time.Since(start); d != 2*handshakeWait {
			t.Errorf("connected after %s", d)
		}
		if st := m.View().Status; st.State != StateConnected || st.Server != "three" || st.Attempt != 0 {
			t.Errorf("status = %+v", st)
		}
	})
}

func TestTheStateShowsTheServerAndTheAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := silentManager(t, "one", "two")
		m.connect()
		time.Sleep(handshakeWait + time.Second)
		if st := m.View().Status; st.State != StateConnecting || st.Server != "two" || st.Attempt != 2 {
			t.Errorf("status = %+v", st)
		}
	})
}

func TestTheOnlyServerOfACityIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := silentManager(t, "one")
		round(m)
		round(m)
		net.silent["one"] = false
		round(m)
		if got := servers(net.take()); got != "one one one" {
			t.Errorf("servers = %s", got)
		}
		expectState(t, "it answers at last", m, StateConnected)
	})
}

func TestEveryServerGetsItsTurnWhenAllAreSilent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := silentManager(t, "a", "b", "c", "d", "e")
		for _, want := range []string{"a b c", "d e a", "a b c", "d e a"} {
			round(m)
			if got := servers(net.take()); got != want {
				t.Errorf("servers = %s, want %s", got, want)
			}
		}
	})
}

func TestReconnectingAsksForAnotherServerFirst(t *testing.T) {
	m, net := connected(t, oneApp())
	net.servers = append(net.servers, TunnelConfig{Server: "two"})
	m.Reconnect(context.Background())
	m.wg.Wait()
	if got := servers(net.take()); got != "two" {
		t.Errorf("servers = %s", got)
	}
}

func TestRetriesSlowDownAndStartAgainAfterASuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := fakeManager(t, oneApp())
		net.providerErr = ErrProviderDown
		for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 5 * time.Minute} {
			round(m)
			st := m.View().Status
			if d := time.Until(st.RetryAt); st.State != StateError || d != want || st.Attempt != i+1 {
				t.Errorf("failure %d: %+v, next in %s, want %s", i+1, st, d, want)
			}
			if m.tick(st.RetryAt.Add(-time.Second), true) {
				t.Error("retries too early")
			}
			if !m.tick(st.RetryAt, false) {
				t.Error("no retry at the first sample after the delay")
			}
		}
		net.providerErr = nil
		round(m)
		if st := m.View().Status; st.State != StateConnected || !st.RetryAt.IsZero() {
			t.Errorf("status = %+v", st)
		}
		net.change(func() { net.state = tunnelState{} })
		if m.tick(time.Now().Add(time.Minute), false) {
			t.Error("a tunnel that did not last is replaced at once")
		}
		if d := time.Until(m.View().Status.RetryAt); d != time.Minute+5*time.Minute {
			t.Errorf("after a short success, next in %s", d)
		}
		round(m)
		time.Sleep(stableAfter)
		net.change(func() { net.providerErr, net.state = ErrProviderDown, tunnelState{} })
		if !m.tick(time.Now(), false) {
			t.Error("a tunnel that lasted is not replaced at once")
		}
		round(m)
		if d := time.Until(m.View().Status.RetryAt); d != 30*time.Second {
			t.Errorf("after a lasting success, next in %s", d)
		}
	})
}

func TestTheRulesAreNeverRemovedWhileServersFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, net := silentManager(t, "one", "two", "three", "four")
		m.connect()
		m.wg.Go(func() { m.monitor(m.ctx) })
		time.Sleep(30 * time.Minute)
		m.cancel()
		m.wg.Wait()
		calls := net.take()
		if n := len(strings.Fields(servers(calls))); n < 12 {
			t.Errorf("only %d servers tried", n)
		}
		for _, c := range calls {
			if c != blocked && c != inPlace && c != "ask provider" && c != "tunnel down" && !strings.HasPrefix(c, "tunnel up ") {
				t.Errorf("unexpected: %s", c)
			}
		}
	})
}

func TestTheSameConnectionErrorIsLoggedOnce(t *testing.T) {
	var out strings.Builder
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	synctest.Test(t, func(t *testing.T) {
		m, net := silentManager(t, "one", "two", "three", "four")
		round(m)
		round(m)
		net.providerErr = ErrProviderDown
		round(m)
		round(m)
	})
	if n := strings.Count(out.String(), "connect: "); n != 2 {
		t.Errorf("%d lines, want one per error:\n%s", n, &out)
	}
}
