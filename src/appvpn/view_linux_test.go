package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// locked changes the state as the code does: published at the end.
func locked(m *Manager, do func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	do()
}

// liveViewLocked is View as it was up to 0.7.0, from the live state, with mu held.
// Kept as it was, to compare.
func liveViewLocked(m *Manager) View {
	apps, _ := listApps(m.opts.AppsDir, m.opts.AppName)
	v := View{
		SignedIn: m.cfg.signedIn(), Provider: m.cfg.Provider, Status: m.status,
		Country: m.cfg.Country, City: m.cfg.City,
		KillSwitch: m.cfg.KillSwitch, BlockIPv6: m.cfg.BlockIPv6, IPv6Blocked: m.cfg.ipv6Blocked(), RulesFailed: m.rulesErr != nil,
		Speed: [][2]int64{}, Leak: m.leaks.result,
		LastLeak: m.leaks.last, LeakRunning: m.leaks.waiting || len(m.leaks.slot) > 0,
		Version: m.version, Account: m.cfg.account(), Last: m.last,
	}
	if v.SignedIn {
		v.ProviderName, v.Status.Protocol = m.cfg.providerName(), m.cfg.protocol()
	} else {
		v.Providers = providerChoices(m.providers)
	}
	facts := m.protectionLocked()
	v.Protection = facts.overall()
	if v.RulesFailed && v.Status.Code == "" { // else the flag alone says it
		v.Status.Code = codeRulesFailed
		if v.Status.Error = textRulesFailed; !v.SignedIn {
			v.Status.Error = textRulesRemain
		}
	}
	v.Status.Reconnecting = m.status.State == StateConnecting && m.last != nil
	v.Apps = appViews(m.cfg, apps, facts)
	v.PortForward = livePortViewLocked(m)
	if use := m.ports.useShownLocked(); v.PortForward != nil && v.PortForward.State == portActive && use.uid != 0 {
		v.PortForward.App = titleOfUser(v.Apps, use.uid)
	}
	for _, s := range m.speed.samples {
		v.Speed = append(v.Speed, [2]int64{int64(s.Down), int64(s.Up)})
	}
	if m.status.State == StateConnected {
		v.TotalDown, v.TotalUp = m.speed.rx-m.speed.rx0, m.speed.tx-m.speed.tx0
	}
	return v
}

// livePortViewLocked is the part of liveViewLocked about the port, as it was too.
func livePortViewLocked(m *Manager) *PortView {
	if !m.cfg.signedIn() || m.portForwarderLocked() == nil {
		return nil
	}
	v := &PortView{On: m.cfg.PortForward, QBittorrent: QBittorrentView{On: m.cfg.QBittorrent, Address: m.cfg.qbittorrentAddress()}}
	t := m.tunnel
	switch {
	case !v.On:
		v.State = portOff
	case t == nil || !t.routed || t.lost || m.status.State != StateConnected:
		v.State = portWaiting
	case t.port.port != 0:
		v.State, v.Port, v.Taken = portActive, t.port.port, t.port.use.foreign
	case !t.PortVia.IsValid():
		v.State = portUnavailable
	case t.port.err != nil:
		v.State, v.Code, v.Error = portFailed, errorCode(t.port.err), portMessage(t.port.err, m.cfg)
	default:
		v.State = portAsking
	}
	web, webErr := parseQBittorrentAddress(v.QBittorrent.Address)
	switch {
	case !v.QBittorrent.On:
		v.QBittorrent.State = qbtOff
	case v.State != portActive, webErr == nil && web.Port() == v.Port:
		v.QBittorrent.State = qbtWaiting
	case m.ports.qbt == nil:
		v.QBittorrent.State = qbtSetting
	default:
		v.QBittorrent.State = m.ports.qbt.state
	}
	return v
}

func asJSON(t *testing.T, v View) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// expectLiveView checks that the window sees the state as it is now, and returns it.
func expectLiveView(t *testing.T, when string, m *Manager) View {
	t.Helper()
	m.mu.mu.Lock() // nothing changes meanwhile, and nothing is published
	defer m.mu.mu.Unlock()
	var v View
	var got, want string
	for range 3 { // a leak test may end in between: the only change without the lock
		v = m.View()
		if got, want = asJSON(t, v), asJSON(t, liveViewLocked(m)); got == want {
			return v
		}
	}
	t.Fatalf("%s:\n got %s\nwant %s", when, got, want)
	return v
}

// installedApps is a folder of apps: mine, theirs and box, a Docker one. Run as
// root, each has its user, else all have the one of the tests.
func installedApps(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for i, name := range []string{"mine", "theirs", "box"} {
		folder := filepath.Join(dir, name, "var")
		if err := errors.Join(os.MkdirAll(folder, 0o755), os.Mkdir(filepath.Join(dir, name, "config"), 0o755)); err != nil {
			t.Fatal(err)
		}
		writeState(t, filepath.Join(dir, name), "manifest", "display_name=The "+name+"\n")
		if os.Getuid() == 0 {
			if err := os.Chown(folder, 21001+i, 21001+i); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeState(t, filepath.Join(dir, "box", "config"), "resource", `{"docker-project":{}}`)
	return dir
}

// randomState gives m any state, even one that never happens.
func randomState(r *rand.Rand, m *Manager) {
	yes := func() bool { return r.IntN(2) == 0 }
	one := func(texts ...string) string { return texts[r.IntN(len(texts))] }
	at := func() time.Time {
		if yes() {
			return time.Time{}
		}
		return time.Unix(1_800_000_000+r.Int64N(1e6), r.Int64N(1e9))
	}
	fail := func() error {
		return []error{nil, errors.New("locked"), ErrProviderDown, errPortRefused, &rateLimitError{time.Minute}}[r.IntN(5)]
	}

	c := Config{KillSwitch: yes(), BlockIPv6: yes(), Country: one("", "FR"), City: one("", "Paris")}
	c.Provider = one("", ProviderNordVPN, ProviderPIA, ProviderPIA, ProviderPIA, ProviderWireGuard, ProviderSurfshark, "openvpn", "unknown")
	c.Token, c.Username, c.ConfName = one("", "short", "a token of more than 32 characters"), one("", "p1234567"), one("", "fr.conf")
	c.PortForward, c.QBittorrent = r.IntN(4) > 0, yes()
	c.QBittorrentAddress = one("", "127.0.0.1:47047", "192.168.1.2:80", "wrong")
	c.AppUIDs = map[string]int{}
	for i, name := range []string{"mine", "theirs", "box", "removed"} {
		if yes() {
			c.Apps = append(c.Apps, name)
		}
		if yes() {
			c.AppUIDs[name] = 21001 + i
		}
	}
	for range r.IntN(3) {
		c.RecoveredUIDs = append(c.RecoveredUIDs, 21001+r.IntN(4))
	}
	m.cfg, m.lost, m.applied, m.rulesErr = c, yes(), yes(), fail()

	m.status = Status{State: one(StateDisconnected, StateConnecting, StateConnected, StateConnected, StateConnected, StateError),
		Error: one("", "text"), Code: one("", "no_server"), RetryAt: at(), Attempt: r.IntN(3), Server: one("", "one"),
		Country: one("", "France"), City: one("", "Paris"), DNS: one("", "10.2.0.1"), PublicIP: one("", testVPN), Since: at(), Handshake: at()}
	m.leaks.result, m.leaks.last, m.last = nil, nil, nil
	m.leaks.proven, m.leaks.waiting = yes(), r.IntN(4) == 0
	if yes() {
		m.leaks.result = &LeakResult{At: at(), App: one("Mine", ""), IP: testVPN, DNS: yes(), IPv6: yes(), NoLeak: yes(), Cause: one("", "cause"), Error: one("", "error")}
	}
	if yes() {
		m.leaks.last = &LastLeak{At: at(), App: "Mine", Verdict: one(verdictLeak, verdictNoLeak)}
	}
	if yes() {
		m.last = &LastTunnel{Server: one("", "one"), Country: "France"}
	}
	m.speed = speedMeter{rx0: 5, tx0: 7, rx: r.Uint64N(1e12), tx: r.Uint64N(1e12)}
	for range r.IntN(5) {
		m.speed.samples = append(m.speed.samples, Sample{r.Float64() * 1e8, r.Float64() * 1e6})
	}

	m.tunnel, m.ports.qbt = nil, nil
	if r.IntN(4) > 0 {
		m.tunnel = &liveTunnel{TunnelConfig: TunnelConfig{Server: "one"}, routed: r.IntN(4) > 0, lost: r.IntN(4) == 0}
		if r.IntN(4) > 0 {
			m.tunnel.PortVia = netip.MustParseAddr("10.2.0.1")
		}
		m.tunnel.port = tunnelPort{err: fail(), use: portUse{tcp: yes(), udp: yes(), uid: []int{0, 21001, 21002, 21009, os.Getuid()}[r.IntN(5)], foreign: r.IntN(4) == 0}}
		if r.IntN(4) > 0 {
			m.tunnel.port.port = 47047
		}
	}
	if yes() {
		m.ports.qbt = &qbtSync{state: one(qbtSetting, qbtSet, qbtNoAnswer)}
	}
}

func TestTheStateIsTheOneThatTheLiveStateGives(t *testing.T) {
	m, err := New(Options{StateDir: t.TempDir(), AppsDir: installedApps(t), AppName: "appvpn"})
	if err != nil {
		t.Fatal(err)
	}
	expectLiveView(t, "new", m)
	const states = 500
	r := rand.New(rand.NewPCG(51, 5))
	different, active, titled := map[string]bool{}, 0, 0
	for i := range states {
		locked(m, func() { randomState(r, m) })
		held := r.IntN(4) == 0 // a leak test runs
		if held {
			m.leaks.slot <- struct{}{}
		}
		v := expectLiveView(t, fmt.Sprintf("state %d", i), m)
		different[asJSON(t, v)] = true
		if p := v.PortForward; p != nil && p.State == portActive {
			active++
			if p.App != "" {
				titled++
			}
		}
		if held {
			<-m.leaks.slot
		}
	}
	// The comparison is worth nothing on states that are all alike.
	if len(different) < states*9/10 || active < states/50 || titled == 0 {
		t.Errorf("%d different states, %d with a port, %d with its app", len(different), active, titled)
	}
}

// The published state is the same for every reader.
func TestAReadChangesNothingInThePublishedState(t *testing.T) {
	l := newPortLab(t, nil)
	l.locked(func() {
		l.status.State = StateConnected
		l.tunnel = &liveTunnel{routed: true}
		l.tunnel.port = tunnelPort{port: 47047, use: portUse{tcp: true, uid: 21001}}
	})
	published := l.shown.Load()
	before := asJSON(t, published.view)
	if v := l.View(); v.PortForward == nil || v.PortForward.App != "mine" {
		t.Fatalf("the app that listens is not shown: %+v", v.PortForward)
	}
	if after := asJSON(t, published.view); after != before {
		t.Errorf("before %s\nafter  %s", before, after)
	}
}

func TestThePublishedStateSharesNothingWithTheLiveOne(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	locked(m, func() {
		m.cfg.RecoveredUIDs = []int{21002}
		m.leaks.result, m.leaks.last, m.last = &LeakResult{App: "Mine"}, &LastLeak{App: "Mine"}, &LastTunnel{Server: "one"}
		m.speed.samples = []Sample{{1, 2}}
	})
	before := asJSON(t, m.View())
	m.cfg.Apps[0], m.cfg.AppUIDs["mine"], m.cfg.RecoveredUIDs[0] = "changed", 0, 0
	m.leaks.result.App, m.leaks.last.App, m.last.Server, m.speed.samples[0].Down = "changed", "changed", "changed", 9
	if after := asJSON(t, m.View()); after != before {
		t.Errorf("before %s\nafter  %s", before, after)
	}
}

// stuckNetwork is a fake whose rules wait, as an iptables whose lock is taken.
type stuckNetwork struct {
	*fakeNetwork
	in, out chan struct{}
}

func (n stuckNetwork) wait() {
	n.in <- struct{}{}
	<-n.out
}

func (n stuckNetwork) apply(fr firewallRules) error { n.wait(); return n.fakeNetwork.apply(fr) }
func (n stuckNetwork) removeRules() error           { n.wait(); return n.fakeNetwork.removeRules() }

// askState is GET /api/state, which never waits, whatever the state.
func askState(t *testing.T, m *Manager) (int, string) {
	t.Helper()
	w, done := httptest.NewRecorder(), make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		api{m: m}.state(w, nil)
	}()
	select {
	case <-done:
		t.Logf("answered %d in %v", w.Code, time.Since(start))
	case <-time.After(5 * time.Second): // milliseconds; more only on a machine that is stuck too
		t.Fatal("no answer")
	}
	return w.Code, strings.TrimSpace(w.Body.String())
}

func TestTheStateIsVouchedForOnlyWhileTheLockIsNotHeldForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, _ := fakeManager(t, oneApp())
		expect := func(when string, want error) {
			t.Helper()
			if _, err := m.CurrentView(); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", when, err, want)
			}
		}
		time.Sleep(time.Hour)
		expect("free for an hour", nil)
		go locked(m, func() { time.Sleep(heldLimit + time.Second) })
		time.Sleep(heldLimit - time.Millisecond)
		expect("held for less than the limit", nil)
		time.Sleep(time.Millisecond)
		expect("held for the limit", errStateTooOld)
		time.Sleep(time.Second)
		synctest.Wait()
		expect("free again", nil)
		time.Sleep(time.Hour)
		expect("free for long", nil)
		go func() { // many changes, each of them short
			for range 10 {
				locked(m, func() { time.Sleep(heldLimit / 2) })
			}
		}()
		for range 10 {
			time.Sleep(heldLimit / 2)
			expect("one change after the other", nil)
		}
	})
}

func TestAPanicWhileTheStateIsPublishedReleasesTheLock(t *testing.T) {
	l := stateLock{publish: func() { panic("publish") }}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("no panic")
			}
		}()
		l.Lock()
		defer l.Unlock()
	}()
	if !l.mu.TryLock() {
		t.Fatal("the lock is still held")
	}
	if l.since.Load() != nil {
		t.Error("the lock is said to be held")
	}
}

func TestTheWindowIsAnsweredWhileANetworkCommandIsStuck(t *testing.T) {
	off := false
	for name, act := range map[string]func(*Manager) error{
		"30 s check": func(m *Manager) error { m.tick(time.Now(), true); return nil },
		"option":     func(m *Manager) error { return m.SetOptions(&off, nil) },
		"app":        func(m *Manager) error { return m.SetApp("mine", false) },
		"sign-out":   func(m *Manager) error { return m.SignOut() },
	} {
		t.Run(name, func(t *testing.T) {
			m, net := connected(t, oneApp())
			stuck := stuckNetwork{net, make(chan struct{}), make(chan struct{})}
			locked(m, func() { m.net = stuck })
			before := asJSON(t, m.View())
			done := make(chan error, 1)
			go func() { done <- act(m) }()
			<-stuck.in // the lock is held, for as long as we want

			// The state before it for a while, then none: nothing confirms it any more.
			for _, c := range []struct {
				held time.Duration
				code int
			}{{0, http.StatusOK}, {heldLimit - time.Second, http.StatusOK}, {heldLimit, http.StatusServiceUnavailable}, {time.Hour, http.StatusServiceUnavailable}} {
				since := time.Now().Add(-c.held)
				m.mu.since.Store(&since)
				code, body := askState(t, m)
				if code != c.code || (body == before) != (code == http.StatusOK) {
					t.Errorf("held for %v: %d %s, want %d and, if it is 200, %s", c.held, code, body, c.code, before)
				}
			}
			close(stuck.out)
			go func() { // the leak test that follows applies nothing, but be sure
				for range stuck.in {
				}
			}()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			m.wg.Wait()
			close(stuck.in)
			after := asJSON(t, expectLiveView(t, "then", m))
			if code, body := askState(t, m); code != http.StatusOK || body != after {
				t.Errorf("once it is over: %d %s, want %s", code, body, after)
			}
			if name != "30 s check" && after == before {
				t.Error("the change is not shown")
			}
		})
	}
}

// Every way to change the state ends with the window seeing it: it reads right after
// each action.
func TestEachChangeIsSeenByTheNextRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, func(c *Config) { c.QBittorrent = true })
		m := l.Manager
		m.opts.AppsDir += "/none" // read at each View, with every process of the machine
		r := rand.New(rand.NewPCG(51, 2))
		yes := func() bool { return r.IntN(2) == 0 }
		web := []string{"127.0.0.1:8080", "127.0.0.1:47047"}
		steps := []struct {
			name string
			do   func()
		}{
			{"sample", func() { m.tick(time.Now(), false) }},
			{"sample", func() { m.tick(time.Now(), false) }},
			{"30 s check", func() { m.tick(time.Now(), true) }},
			{"connect", m.connect},
			{"kill switch", func() { on := yes(); m.SetOptions(&on, nil) }},
			{"IPv6", func() { on := yes(); m.SetOptions(nil, &on) }},
			{"port", func() { m.SetPortForward(r.IntN(4) > 0) }},
			{"qBittorrent", func() { m.SetQBittorrent(yes(), &web[r.IntN(2)]) }},
			{"app", func() {
				if r.IntN(4) == 0 {
					m.SetApp("mine", false)
				}
			}},
			{"location", func() { m.SetLocation(t.Context(), Location{Country: []string{"FR", "CH"}[r.IntN(2)]}) }},
			{"reconnect", func() { m.Reconnect(t.Context()) }},
			{"leak test", func() { m.LeakTest(t.Context()) }},
			{"sign-in", func() { m.SignIn(t.Context(), ProviderNordVPN, Credentials{Token: "test"}) }},
			{"sign-in, app chosen", func() {
				locked(m, func() { m.cfg.Apps, m.cfg.AppUIDs = []string{"mine"}, map[string]int{"mine": 21001} })
				m.SignIn(t.Context(), ProviderNordVPN, Credentials{Token: "other"})
			}},
			{"sign-out", func() {
				if r.IntN(3) == 0 {
					m.SignOut()
				}
			}},
			{"rules", func() {
				l.net.change(func() { l.net.fail = []error{nil, nil, errors.New("locked")}[r.IntN(3)] })
			}},
			{"provider", func() {
				l.net.change(func() { l.net.providerErr = []error{nil, nil, ErrProviderDown}[r.IntN(3)] })
			}},
			{"tunnel", func() {
				l.net.change(func() {
					l.net.state.up, l.net.state.handshake = r.IntN(4) > 0, time.Now()
				})
			}},
			{"listeners", func() { l.listen([]string{"", theApp, theApp + " tcp/0.0.0.0:47047/other"}[r.IntN(3)]) }},
			{"time", func() { time.Sleep(time.Duration(r.IntN(120)) * time.Second) }},
		}
		seen := map[string]int{}
		for i := range 4000 {
			s := steps[r.IntN(len(steps))]
			s.do()
			expectLiveView(t, fmt.Sprintf("step %d, right after: %s", i, s.name), m)
			synctest.Wait()
			v := expectLiveView(t, fmt.Sprintf("step %d, a moment after: %s", i, s.name), m)
			seen[v.Status.State]++
			seen[v.Protection]++
			if v.PortForward != nil {
				seen["port "+v.PortForward.State]++
			}
		}
		for _, want := range []string{StateConnected, StateConnecting, StateError, StateDisconnected, protectionProtected, protectionUnknown,
			protectionBlocked, protectionExposed, protectionNone, "port " + portActive, "port " + portWaiting, "port " + portOff} {
			if seen[want] == 0 {
				t.Errorf("never %s: %v", want, seen)
			}
		}
	})
}

// The slot of the leak test is taken and freed without the lock.
func TestALeakTestThatHasEndedAlwaysComesWithItsResult(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	result := &LeakResult{App: "Mine"}
	locked(m, func() { m.leaks.result = result })
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 20_000 {
			m.leaks.takeSlot(context.Background())
			locked(m, func() { m.leaks.result = nil })
			locked(m, func() { m.leaks.result = result })
			m.leaks.freeSlot()
		}
	}()
	// More readers than processors: one that is interrupted halfway must not mix two
	// states.
	var readers sync.WaitGroup
	for range 4 * runtime.GOMAXPROCS(0) {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					if s, testing := m.lastShown(); !testing && s.view.Leak == nil {
						t.Error("the test is over, without its result")
						return
					}
				}
			}
		})
	}
	readers.Wait()
}

// For the race detector: the window reads while everything else runs.
func TestTheWindowReadsWhileTheStateChanges(t *testing.T) {
	l := newPortLab(t, func(c *Config) { c.QBittorrent = true })
	l.listen(theApp)
	m := l.Manager
	m.connect()
	stop := make(chan struct{})
	var readers, writers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					if v := m.View(); v.Protection == "" || v.Apps == nil || v.Speed == nil {
						t.Errorf("not a whole state: %+v", v)
						return
					}
				}
			}
		})
	}
	for _, act := range []func(i int){
		func(i int) { m.tick(time.Now(), i%2 == 0) },
		func(i int) { on := i%3 > 0; m.SetOptions(&on, nil) },
		func(i int) { m.SetPortForward(i%4 > 0) },
		func(int) { m.LeakTest(context.Background()) },
		func(i int) {
			if i%10 == 9 {
				m.SignOut()
				m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"})
			}
			m.Reconnect(context.Background())
		},
	} {
		writers.Go(func() {
			for i := range 40 {
				act(i)
			}
		})
	}
	writers.Wait()
	m.wg.Wait()
	close(stop)
	readers.Wait()
	if v := expectLiveView(t, "then", m); !slices.Contains([]string{StateConnected, StateConnecting}, v.Status.State) {
		t.Errorf("not connected in the end: %+v", v.Status)
	}
}
