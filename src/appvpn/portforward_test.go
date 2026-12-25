//go:build linux

package appvpn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

// forwardingProvider also forwards a port.
type forwardingProvider struct {
	fakeProvider
	mu     sync.Mutex
	err    error           // of the next requests
	wait   chan struct{}   // nil: the answer comes at once
	claims []portClaim     // received
	loc    Location        // of the last connection
	asked  context.Context // of the last request
	refuse bool            // the claim too
	forgot []bool          // at each forget: was that request cancelled
}

func (p *forwardingProvider) forget(Credentials) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.forgot = append(p.forgot, p.asked != nil && p.asked.Err() != nil)
}

var canaryClaim = portClaim{"canary-payload", "canary-signature"}

func (p *forwardingProvider) Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error) {
	p.mu.Lock()
	p.loc = loc
	p.mu.Unlock()
	return p.fakeProvider.Tunnels(ctx, c, loc, failed)
}

func (p *forwardingProvider) forwardPort(ctx context.Context, _ Credentials, _ TunnelConfig, claim portClaim, _ *net.Dialer, usable func(uint16) bool) (forwardedPort, portClaim, error) {
	p.mu.Lock()
	err, wait, refuse := p.err, p.wait, p.refuse
	p.asked = ctx
	p.claims = append(p.claims, claim)
	p.mu.Unlock()
	if wait != nil {
		<-wait
	}
	switch {
	case err != nil && refuse:
		return forwardedPort{}, portClaim{}, err
	case err != nil:
		return forwardedPort{}, claim, err
	case claim == portClaim{} && !usable(47047):
		return forwardedPort{}, claim, errPortUnusable
	}
	return forwardedPort{47047, 10 * time.Minute}, canaryClaim, nil
}

func (p *forwardingProvider) change(do func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	do()
}

func (p *forwardingProvider) take() []portClaim {
	p.mu.Lock()
	defer p.mu.Unlock()
	claims := p.claims
	p.claims = nil
	return claims
}

const (
	theApp   = "tcp/0.0.0.0:47047/app udp/0.0.0.0:47047/app"
	portOpen = inPlace + " port 47047 tcp true udp true"
)

// portLab is a manager with a provider that forwards a port, on a fake network.
type portLab struct {
	t *testing.T
	*Manager
	net      *fakeNetwork
	provider *forwardingProvider
	mu       sync.Mutex
	sockets  []listener
}

func newPortLab(t *testing.T, change func(*Config)) *portLab {
	t.Helper()
	cfg := oneApp()
	cfg.PortForward = true
	if change != nil {
		change(&cfg)
	}
	m, network := fakeManager(t, cfg)
	l := &portLab{t: t, Manager: m, net: network, provider: &forwardingProvider{fakeProvider: fakeProvider{network}}}
	network.servers = []TunnelConfig{{Server: "one", DNS: netip.MustParseAddr("10.2.0.1"), PortVia: netip.MustParseAddr("10.2.0.1")}}
	locked(m, func() { m.providers = map[string]Provider{ProviderNordVPN: l.provider} })
	m.ports.listeners = func() ([]listener, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.sockets, nil
	}
	m.ports.networks = func() (ownNetworks, error) { return piaHome, nil }
	return l
}

func (l *portLab) listen(sockets string) {
	l.t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sockets = listenersOf(l.t, sockets)
}

// samples lets the monitor run for this long, in a synctest bubble. A tunnel
// that shows no new handshake would be replaced: this one always has one.
func (l *portLab) samples(d time.Duration) {
	l.t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); {
		time.Sleep(sampleEvery)
		l.net.change(func() {
			if l.net.state.exists {
				l.net.state.handshake = time.Now()
			}
		})
		if l.tick(time.Now(), false) {
			l.t.Fatal("the port made the tunnel reconnect")
		}
		synctest.Wait()
	}
}

func (l *portLab) connected() {
	l.t.Helper()
	l.connect()
	synctest.Wait()
	expectState(l.t, "connect", l.Manager, StateConnected)
}

func (l *portLab) expect(when, state string, calls ...string) *PortView {
	l.t.Helper()
	v := l.View()
	if v.PortForward == nil || v.PortForward.State != state {
		l.t.Fatalf("%s: %+v, want %s", when, v.PortForward, state)
	}
	if active := state == portActive; (v.PortForward.Port == 47047) != active || (v.PortForward.Error != "") != (state == portFailed) {
		l.t.Errorf("%s: %+v", when, v.PortForward)
	}
	expectCalls(l.t, when, l.net.take(), calls...)
	return v.PortForward
}

func TestThePortOpensOnlyOnceItIsGivenAndForTheChosenAppsAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		if v := l.expect("before the connection", portWaiting); v.QBittorrent != (QBittorrentView{false, defaultQBittorrent, qbtOff}) {
			t.Errorf("qBittorrent %+v", v.QBittorrent)
		}
		wait := make(chan struct{})
		l.provider.change(func() { l.provider.wait = wait })
		l.listen(theApp)
		l.connected()
		l.expect("connected", portAsking, blocked, "ask provider", "tunnel up one", "route", inPlace)
		l.samples(4 * time.Second)
		l.expect("asked", portAsking)
		close(wait)
		synctest.Wait()
		if v := l.expect("given", portActive, portOpen); v.App != "mine" || v.Taken {
			t.Errorf("given: %+v", v)
		}
		l.samples(10 * time.Second)
		l.expect("nothing changes", portActive)

		l.listen(theApp + " udp/192.168.1.2:47047/other")
		l.samples(sampleEvery)
		if v := l.expect("another program too", portActive, inPlace); v.App != "" || !v.Taken {
			t.Errorf("another program: %+v", v)
		}
		l.listen("tcp/0.0.0.0:47047/app")
		l.samples(sampleEvery)
		l.expect("the app alone, with TCP", portActive, inPlace+" port 47047 tcp true udp false")
		l.listen("")
		l.samples(sampleEvery)
		if v := l.expect("nobody", portActive, inPlace); v.App != "" || v.Taken {
			t.Errorf("nobody: %+v", v)
		}
		l.listen(theApp)
		l.samples(sampleEvery)
		l.expect("the app again", portActive, portOpen)
		if err := l.SetApp("mine", false); err != nil {
			t.Fatal(err)
		}
		l.expect("the app is not chosen any more", portActive, "apply [] kill switch true tunnel true")
		if n := len(l.provider.take()); n != 1 {
			t.Errorf("asked %d times", n)
		}
	})
}

func TestThePortIsRenewedAndClosedFifteenMinutesAfterTheLastTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.net.take()
		if claims := l.provider.take(); !slices.Equal(claims, []portClaim{{}}) {
			t.Errorf("first request with %q", claims)
		}
		l.samples(29 * time.Minute)
		if claims := l.provider.take(); !slices.Equal(claims, []portClaim{canaryClaim, canaryClaim}) {
			t.Errorf("29 minutes later: %d requests", len(claims))
		}
		l.expect("renewed", portActive)

		l.provider.change(func() { l.provider.err = fmt.Errorf("x: %w", ErrProviderDown) })
		l.samples(5 * time.Minute) // the last one accepted was at 20 minutes, now 34
		l.expect("not renewed", portActive)
		l.samples(2 * time.Minute)
		if v := l.expect("15 minutes", portFailed, inPlace); v.Code != "provider_down" || v.QBittorrent.State != qbtOff {
			t.Errorf("15 minutes: %+v", v)
		}
		if n := len(l.provider.take()); n < 3 || n > 6 {
			t.Errorf("%d requests while it fails", n)
		}
		if v := l.View(); v.Status.State != StateConnected || v.Protection != protectionProtected || v.Status.Error != "" || len(l.failed) != 0 || l.backoff.step != 0 {
			t.Errorf("the tunnel suffers: %+v, protection %s", v.Status, v.Protection)
		}
		l.provider.change(func() { l.provider.err = nil })
		l.samples(6 * time.Minute)
		l.expect("answers again", portActive, portOpen)
		if claims := l.provider.take(); len(claims) == 0 || claims[0] != canaryClaim {
			t.Errorf("then with %q", claims)
		}
	})
}

func TestThePortIsClosedBeforeTheNextTunnelWhichGetsTheSameOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.net.take()
		l.provider.take()
		l.Reconnect(context.Background())
		synctest.Wait()
		l.expect("another tunnel", portAsking, "ask provider", inPlace, "tunnel up one", "route", inPlace)
		l.samples(sampleEvery)
		l.expect("asked again", portActive, portOpen)
		if claims := l.provider.take(); !slices.Equal(claims, []portClaim{canaryClaim}) {
			t.Errorf("with %q", claims)
		}

		// The answer for a tunnel that is not there any more.
		wait := make(chan struct{})
		l.provider.change(func() { l.provider.wait = wait })
		l.samples(10 * time.Minute)
		l.net.take()
		l.Reconnect(context.Background())
		synctest.Wait()
		close(wait)
		synctest.Wait()
		l.expect("late answer", portAsking, "ask provider", inPlace, "tunnel up one", "route", inPlace)

		// The next run has the same one.
		l.samples(sampleEvery)
		if cfg, err := loadConfig(l.opts.StateDir); err != nil || cfg.claim() != canaryClaim {
			t.Errorf("saved %+v, %v", cfg.portSettings, err)
		}
	})
}

func TestNothingOfThePortStaysAfterASignOutEvenDuringARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		wait := make(chan struct{})
		l.provider.change(func() { l.provider.wait = wait })
		l.samples(sampleEvery)
		l.net.take()
		if err := l.SignOut(); err != nil {
			t.Fatal(err)
		}
		close(wait)
		synctest.Wait()
		l.samples(10 * time.Second)
		expectCalls(t, "signed out", l.net.take(), "remove rules", "tunnel down")
		if cfg, err := loadConfig(l.opts.StateDir); err != nil || cfg.portSettings != (portSettings{}) || l.open != (openPort{}) {
			t.Errorf("left: %+v, %v, %+v", cfg.portSettings, err, l.open)
		}
		if l.View().PortForward != nil {
			t.Error("a port while signed out")
		}
	})
}

func TestAStopClosesThePort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.expect("open", portActive, blocked, "ask provider", "tunnel up one", "route", inPlace, portOpen)
		l.Stop()
		expectCalls(t, "stop", l.net.take(), blocked, "tunnel down")
	})
}

func TestTheSwitchClosesThePortAtOnceAndForgetsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, func(c *Config) { c.PortForward = false })
		l.listen(theApp)
		l.connected()
		l.samples(20 * time.Minute)
		l.expect("off", portOff, blocked, "ask provider", "tunnel up one", "route", inPlace)
		if n := len(l.provider.take()); n != 0 || l.provider.loc.ForwardsPort {
			t.Errorf("off: %d requests, %+v", n, l.provider.loc)
		}
		if err := l.SetPortForward(true); err != nil {
			t.Fatal(err)
		}
		l.expect("on", portAsking) // no reconnection
		l.samples(sampleEvery)
		l.expect("given", portActive, portOpen)
		l.mu.Lock()
		leak := l.leaks.result
		l.mu.Unlock()
		if err := l.SetPortForward(false); err != nil {
			t.Fatal(err)
		}
		l.expect("off again", portOff, inPlace)
		if l.leaks.result != leak || l.cfg.claim() != (portClaim{}) {
			t.Errorf("leak test %v, claim %v", l.leaks.result, l.cfg.claim())
		}
		if err := l.SetPortForward(true); err != nil {
			t.Fatal(err)
		}
		l.net.change(func() { l.net.fail = errors.New("locked") })
		l.samples(sampleEvery)
		if err := l.SetPortForward(false); !errors.Is(err, ErrRulesFailed) {
			t.Errorf("a port that cannot be closed: %v", err)
		}
	})
}

func TestTheConnectionPrefersTheServersThatForwardAPort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.net.change(func() { l.net.servers[0].PortVia = netip.Addr{} }) // this one does not
		l.connected()
		l.samples(time.Minute)
		if !l.provider.loc.ForwardsPort {
			t.Error("the provider does not know that a port is wanted")
		}
		l.net.take()
		l.expect("no port there", portUnavailable)
		if n := len(l.provider.take()); n != 0 {
			t.Errorf("%d requests", n)
		}
	})
}

func TestAPortUsedByTheNASOrByTheWebInterfaceIsNotTaken(t *testing.T) {
	for name, c := range map[string]struct {
		sockets, web, state string
	}{
		"free":                            {"", "", portActive},
		"another program":                 {"tcp/127.0.0.1:47047/root", "", portFailed},
		"qBittorrent's page, stopped now": {"", "127.0.0.1:47047", portFailed},
	} {
		synctest.Test(t, func(t *testing.T) {
			l := newPortLab(t, func(cfg *Config) { cfg.QBittorrentAddress = c.web })
			l.listen(c.sockets)
			l.connected()
			l.samples(sampleEvery)
			l.net.take()
			if v := l.expect(name, c.state); c.state == portFailed && v.Code != "port_unusable" {
				t.Errorf("%s: %+v", name, v)
			}
		})
	}
}

func TestThePortStaysClosedWhenTheSocketsCannotBeRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, func(c *Config) { c.setClaim(canaryClaim) })
		l.ports.listeners = func() ([]listener, error) { return listenersOf(t, theApp), errors.New("unreadable") }
		l.connected()
		l.samples(10 * time.Second)
		l.expect("unreadable", portActive, blocked, "ask provider", "tunnel up one", "route", inPlace, inPlace)
	})
}

func TestQBittorrentGetsThePortWhenItIsActiveAndKeepsItAfter(t *testing.T) {
	f := newFakeQBittorrent(t)
	at := f.addr().String()
	l := newPortLab(t, func(c *Config) { c.QBittorrent, c.QBittorrentAddress = true, at })
	sample := func(when string, later time.Duration, want string, requests ...string) {
		t.Helper()
		l.tick(time.Now().Add(later), false)
		l.wg.Wait()
		l.tick(time.Now(), false) // the port may have come during the first one
		l.wg.Wait()
		if v := l.View().PortForward; v.QBittorrent != (QBittorrentView{true, at, want}) {
			t.Errorf("%s: %+v, want %s", when, v, want)
		}
		if got := f.take(); !slices.Equal(got, requests) {
			t.Errorf("%s: asked %q", when, got)
		}
	}
	sample("not connected", 0, qbtWaiting)
	l.connect()
	l.wg.Wait()
	sample("qBittorrent is stopped", 0, qbtNoAnswer)
	l.listen("tcp/" + at + "/app")
	sample("started, before the next try", 2*time.Second, qbtNoAnswer)
	sample("started", qbtRetry, qbtSet, qbtRead, qbtWrite, qbtRead)
	sample("half a minute later", qbtRetry, qbtSet)
	f.mu.Lock()
	f.port = 1 // changed by hand
	f.mu.Unlock()
	sample("a minute later", qbtCheck+time.Second, qbtSet, qbtRead, qbtWrite, qbtRead)
	l.listen("tcp/" + at + "/other")
	sample("another program", qbtCheck+time.Second, qbtNotChosen)
	l.listen("tcp/" + at + "/app")
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }
	f.mu.Unlock()
	sample("it wants a password", qbtRetry+time.Second, qbtLoginNeeded, qbtRead)
	l.ports.networks = func() (ownNetworks, error) { return nil, nil }
	sample("loopback is always ours", qbtRetry+time.Second, qbtLoginNeeded, qbtRead)

	if err := l.SetQBittorrent(false, nil); err != nil {
		t.Fatal(err)
	}
	l.tick(time.Now().Add(2*time.Minute), false)
	l.wg.Wait()
	if v := l.View().PortForward.QBittorrent; v != (QBittorrentView{false, at, qbtOff}) || len(f.take()) != 0 {
		t.Errorf("off: %+v", v)
	}
}

func TestThePortSettingsAreCheckedByTheAPI(t *testing.T) {
	l := newPortLab(t, func(c *Config) { c.PortForward = false })
	srv := managerServer(t, l.Manager)
	act := func(path, body string, status int, want string) {
		t.Helper()
		if code, answer := post(t, srv, path, body); code != status || !strings.Contains(answer, want) {
			t.Errorf("%s %s: %d %s, want %d %s", path, body, code, answer, status, want)
		}
	}
	const ok, bad = http.StatusOK, http.StatusBadRequest
	act("qbittorrent", `{"on":true}`, bad, `"code":"bad_request"`) // no port forwarding
	act("options", `{"portForward":"yes"}`, bad, `"code":"bad_request"`)
	act("options", `{"portForward":true}`, ok, `"portForward":{"on":true,"state":"waiting","qbittorrent":{"on":false,"address":"127.0.0.1:8080","state":"off"}}`)
	act("qbittorrent", `{"address":"127.0.0.1:80"}`, bad, `"code":"bad_request"`)
	act("qbittorrent", `{"on":true}`, ok, `"qbittorrent":{"on":true,"address":"127.0.0.1:8080","state":"waiting"}`)
	act("qbittorrent", `{"on":true,"address":"http://127.0.0.1:48080/"}`, ok, `"address":"127.0.0.1:48080"`)
	act("qbittorrent", `{"on":true,"address":"nas:8080"}`, bad, `"error":"Enter an address and a port, such as 127.0.0.1:8080.","code":"invalid_address"`)
	act("qbittorrent", `{"on":true,"address":""}`, bad, `"code":"invalid_address"`)
	act("qbittorrent", `{"on":true,"address":"192.168.1.1:8080"}`, bad, `"code":"invalid_address"`)
	act("qbittorrent", `{"on":false}`, ok, `"qbittorrent":{"on":false,"address":"127.0.0.1:48080","state":"off"}`)
	act("options", `{"portForward":false,"blockIPv6":false}`, ok, `"blockIPv6":false`)
	if l.config().PortForward {
		t.Error("still on")
	}

	locked(l.Manager, func() { l.providers[ProviderNordVPN] = fakeProvider{l.net} })
	act("options", `{"portForward":true}`, bad, `"code":"bad_request"`)
	act("qbittorrent", `{"on":true}`, bad, `"code":"bad_request"`)
	if l.View().PortForward != nil {
		t.Error("a port for a provider that has none")
	}
	if err := l.SignOut(); err != nil {
		t.Fatal(err)
	}
	act("options", `{"portForward":true}`, bad, `"code":"bad_request"`)
}

func TestTheSecretsOfThePortAreNeverShownNorLogged(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	l := newPortLab(t, nil)
	l.listen(theApp)
	srv := managerServer(t, l.Manager)
	l.connect()
	l.wg.Wait()
	l.tick(time.Now(), false)
	l.wg.Wait()
	_, state := post(t, srv, "options", `{"portForward":true}`)
	_, report := post(t, srv, "diagnostics", `{}`)
	if !strings.Contains(state, `"port":47047`) || !strings.Contains(report, "Port forwarding: active") {
		t.Errorf("no port:\n%s\n%s", state, report)
	}
	for _, text := range []string{state, report, logged.String()} {
		if strings.Contains(text, "canary") {
			t.Errorf("a secret in\n%s", text)
		}
	}
	if strings.Contains(logged.String(), "47047") {
		t.Errorf("the port in the log:\n%s", &logged)
	}
}

func TestARunningRequestEndsBeforeTheOldAccountIsForgotten(t *testing.T) {
	for name, leave := range map[string]func(*portLab) error{
		"sign-out": func(l *portLab) error { return l.SignOut() },
		"another account": func(l *portLab) error {
			return l.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "other"})
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			l := newPortLab(t, nil)
			l.connected()
			wait := make(chan struct{})
			l.provider.change(func() { l.provider.wait = wait })
			l.samples(sampleEvery)
			if err := leave(l); err != nil {
				t.Fatal(err)
			}
			close(wait)
			synctest.Wait()
			if !slices.Equal(l.provider.forgot, []bool{true}) {
				t.Errorf("%s: cancelled when forgotten: %v", name, l.provider.forgot)
			}
			if l.config().claim() == canaryClaim {
				t.Errorf("%s: the late answer is saved", name)
			}
		})
	}
}

func TestThePortIsAskedAgainAfterARepair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.connected()
		l.samples(sampleEvery)
		l.provider.take()
		l.locked(func() { l.repairLocked(time.Now(), "test") })
		l.samples(3 * sampleEvery)
		if n := len(l.provider.take()); n != 1 {
			t.Errorf("asked %d times", n)
		}
	})
}

func (l *portLab) locked(do func()) { locked(l.Manager, do) }

func TestARefusedPortIsClosedAtOnceAndHiddenInTheReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.expect("open", portActive, blocked, "ask provider", "tunnel up one", "route", inPlace, portOpen)
		const rules = "-A APPVPN_IN -p tcp -m tcp ! --dport 47047 -j DROP\n-A APPVPN_IN -m conntrack --ctorigdstport 47047 -j RETURN"
		report := func(when string) {
			t.Helper()
			if text := l.Diagnostics(func(string, string, ...string) (string, error) { return rules, nil }); strings.Contains(text, "47047") {
				t.Errorf("%s: the port is in the report", when)
			}
		}
		report("open")
		l.locked(func() { l.tunnel.port.next = time.Time{} })
		l.provider.change(func() { l.provider.err, l.provider.refuse = errPortRefused, true })
		l.net.change(func() { l.net.fail = errors.New("locked") })
		l.samples(sampleEvery)
		if v := l.View().PortForward; v.State != portFailed || v.Code != "port_refused" || v.Port != 0 {
			t.Errorf("refused: %+v", v)
		}
		report("refused, its rule still there")
		l.net.change(func() { l.net.fail = nil })
		l.net.take()
		l.samples(sampleEvery)
		expectCalls(t, "closed", l.net.take(), inPlace)
	})
}

// clockSet is t as if the wall clock had been moved by this much, the monotonic one
// untouched: what a sleep of the NAS or a new time does.
func clockSet(t *testing.T, at time.Time, by time.Duration) time.Time {
	t.Helper()
	moved := at
	*(*uint64)(unsafe.Pointer(&moved)) += uint64(by/time.Second) << 30
	if moved.Sub(at) != 0 || moved.Round(0).Sub(at.Round(0)) != by {
		t.Fatal("time.Time has changed: this helper must follow")
	}
	return moved
}

func TestTheTimeOfAPortCountsTheSleepOfTheNAS(t *testing.T) {
	now := time.Now()
	for by, want := range map[time.Duration]time.Duration{0: 5 * time.Minute, time.Hour: 65 * time.Minute, -time.Hour: 5 * time.Minute} {
		if got := elapsed(now, clockSet(t, now.Add(5*time.Minute), by)); got != want {
			t.Errorf("clock moved by %v: %v, want %v", by, got, want)
		}
	}
	l := newPortLab(t, nil)
	l.listen(theApp)
	l.connect()
	l.wg.Wait()
	l.tick(time.Now(), false)
	l.wg.Wait()
	l.provider.take()
	l.provider.change(func() { l.provider.err = fmt.Errorf("x: %w", ErrProviderDown) })
	l.tick(clockSet(t, time.Now(), 11*time.Minute), false)
	l.wg.Wait()
	if v, n := l.View().PortForward, len(l.provider.take()); v.State != portActive || n != 1 {
		t.Errorf("after 11 minutes of sleep: %+v, asked %d times", v, n)
	}
	l.tick(clockSet(t, time.Now(), 16*time.Minute), false)
	l.wg.Wait()
	if v := l.View().PortForward; v.State != portFailed || l.open != (openPort{}) {
		t.Errorf("after 16 minutes of sleep: %+v, open %+v", v, l.open)
	}
}

func TestTheWebInterfaceOfQBittorrentIsNeverOpened(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, nil)
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.net.take()
		web := "127.0.0.1:47047"
		if err := l.SetQBittorrent(true, &web); err != nil {
			t.Fatal(err)
		}
		l.samples(sampleEvery)
		if v := l.expect("set after the port", portActive, inPlace); !v.Taken || v.App != "" || v.QBittorrent.State != qbtWaiting || l.ports.qbt != nil {
			t.Errorf("set after the port: %+v", v)
		}
	})
	synctest.Test(t, func(t *testing.T) { // a port kept from before is not checked as a new one
		l := newPortLab(t, func(c *Config) { c.QBittorrentAddress = "127.0.0.1:47047"; c.setClaim(canaryClaim) })
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		if v := l.View().PortForward; !v.Taken || l.open != (openPort{}) {
			t.Errorf("set before the port: %+v", v)
		}
	})
}

func TestTheOptionsAreSavedTogetherEvenWhenTheRulesFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newPortLab(t, func(c *Config) { c.KillSwitch = false })
		l.listen(theApp)
		l.connected()
		l.samples(sampleEvery)
		l.net.change(func() { l.net.fail = errors.New("locked") })
		err := api{m: l.Manager}.options(nil, []byte(`{"portForward":false,"killSwitch":true}`))
		if cfg := l.config(); !errors.Is(err, ErrRulesFailed) || cfg.PortForward || !cfg.KillSwitch {
			t.Errorf("%v, saved %v and kill switch %v", err, cfg.PortForward, cfg.KillSwitch)
		}
		if err := l.SetPortForward(false); !errors.Is(err, ErrRulesFailed) {
			t.Errorf("again, the rule still there: %v", err)
		}
	})
}

func TestNothingIsWrittenInQBittorrentForAnAccountThatLeft(t *testing.T) {
	for name, leave := range map[string]func(*portLab) error{
		"sign-out": func(l *portLab) error { return l.SignOut() },
		"another account": func(l *portLab) error {
			return l.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "other"})
		},
	} {
		f := newFakeQBittorrent(t)
		at := f.addr().String()
		l := newPortLab(t, func(c *Config) { c.QBittorrent, c.QBittorrentAddress = true, at })
		l.listen("tcp/" + at + "/app")
		in, hold := make(chan struct{}), make(chan struct{})
		f.answer = func(w http.ResponseWriter, _ *http.Request) {
			close(in)
			<-hold
			fmt.Fprint(w, `{"listen_port":1,"upnp":true}`)
		}
		l.connect()
		l.wg.Wait()
		l.tick(time.Now(), false)
		l.wg.Wait()
		l.tick(time.Now(), false)
		<-in
		if err := leave(l); err != nil {
			t.Fatal(err)
		}
		close(hold)
		l.wg.Wait()
		if got := f.take(); !slices.Equal(got, []string{qbtRead}) {
			t.Errorf("%s: asked %q", name, got)
		}
	}
}
