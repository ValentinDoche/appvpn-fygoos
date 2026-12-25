package appvpn

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// keeperLab is a portKeeper without a Manager: it is its host, its provider and its
// lock, and records what the rules would open each time they are asked for.
type keeperLab struct {
	*portKeeper
	fakeProvider
	lock    sync.Mutex
	wg      sync.WaitGroup
	at      portSetting
	applied []openPort
	asked   int
	answer  func(portClaim) (forwardedPort, portClaim, error)
}

func (l *keeperLab) portSettingLocked() portSetting  { return l.at }
func (l *keeperLab) saveClaimLocked(claim portClaim) { l.at.cfg.setClaim(claim) }
func (l *keeperLab) background(work func())          { l.wg.Go(work) }
func (l *keeperLab) applyRulesLocked() error {
	l.applied = append(l.applied, l.openLocked())
	return nil
}

func (l *keeperLab) forwardPort(_ context.Context, _ Credentials, _ TunnelConfig, claim portClaim, _ *net.Dialer, _ func(uint16) bool) (forwardedPort, portClaim, error) {
	l.lock.Lock() // it would wait for ever if the lock was held during a request
	defer l.lock.Unlock()
	l.asked++
	return l.answer(claim)
}

func newKeeperLab(t *testing.T) *keeperLab {
	l := &keeperLab{answer: func(portClaim) (forwardedPort, portClaim, error) {
		return forwardedPort{47047, 10 * time.Minute}, canaryClaim, nil
	}}
	cfg := oneApp()
	cfg.PortForward = true
	l.at = portSetting{ctx: t.Context(), cfg: cfg, forwarder: l, connected: true,
		tunnel: &liveTunnel{TunnelConfig: TunnelConfig{PortVia: netip.MustParseAddr("10.2.0.1")}, routed: true}}
	l.portKeeper = &portKeeper{mu: &l.lock, host: l,
		listeners: func() ([]listener, error) { return listenersOf(t, theApp), nil },
		networks:  func() (ownNetworks, error) { return piaHome, nil }}
	return l
}

func (l *keeperLab) locked(do func()) {
	l.lock.Lock()
	defer l.lock.Unlock()
	do()
}

// sample is a check of the monitor, and the answer to the request it may make.
func (l *keeperLab) sample() {
	l.locked(func() { l.checkLocked(time.Now()) })
	l.wg.Wait()
}

func (l *keeperLab) takeApplied() []openPort {
	list := l.applied
	l.applied = nil
	return list
}

var fullyOpen = openPort{port: 47047, tcp: true, udp: true}

func TestAPortIsAskedOnlyThroughATunnelInUseThatCanHaveOne(t *testing.T) {
	for name, change := range map[string]func(*portSetting){
		"":                        func(*portSetting) {},
		"no tunnel":               func(s *portSetting) { s.tunnel = nil },
		"turned off":              func(s *portSetting) { s.cfg.PortForward = false },
		"a provider without":      func(s *portSetting) { s.forwarder = nil },
		"not routed yet":          func(s *portSetting) { s.tunnel.routed = false },
		"to be replaced":          func(s *portSetting) { s.tunnel.lost = true },
		"a server without":        func(s *portSetting) { s.tunnel.PortVia = netip.Addr{} },
		"not connected":           func(s *portSetting) { s.connected = false },
		"asked again later":       func(s *portSetting) { s.tunnel.port.next = time.Now().Add(time.Hour) },
		"a request already there": func(s *portSetting) { s.tunnel.port.cancel = func() {} },
	} {
		l := newKeeperLab(t)
		change(&l.at)
		l.sample()
		if (l.asked == 1) != (name == "") || (len(l.applied) == 1) != (name == "") {
			t.Errorf("%q: asked %d times, rules %v", name, l.asked, l.applied)
		}
	}
}

func TestTheRulesAreAskedForWhenThePortComesOrGoesAndNeverForARenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newKeeperLab(t)
		expect := func(when string, want ...openPort) {
			t.Helper()
			l.sample()
			if got := l.takeApplied(); !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", when, got, want)
			}
		}
		expect("given", fullyOpen)
		if l.at.cfg.claim() != canaryClaim {
			t.Error("what gives the same port again is not kept")
		}
		time.Sleep(10 * time.Minute)
		expect("renewed")
		if l.asked != 2 {
			t.Errorf("asked %d times", l.asked)
		}
		l.answer = func(claim portClaim) (forwardedPort, portClaim, error) {
			return forwardedPort{}, claim, ErrProviderDown
		}
		time.Sleep(10 * time.Minute)
		expect("no answer: still ours")
		time.Sleep(portLife)
		expect("too old: the check of the rules does it")
		l.locked(func() {
			if open := l.openLocked(); open != (openPort{}) {
				t.Errorf("too old: %v may still enter", open)
			}
		})
		l.answer = func(portClaim) (forwardedPort, portClaim, error) {
			return forwardedPort{47047, time.Minute}, canaryClaim, nil
		}
		time.Sleep(time.Hour)
		expect("again", fullyOpen)
		l.answer = func(portClaim) (forwardedPort, portClaim, error) {
			return forwardedPort{}, portClaim{}, errPortRefused
		}
		time.Sleep(time.Minute)
		expect("refused: closed at once", openPort{})
		if l.at.cfg.claim() != (portClaim{}) {
			t.Error("the claim that was refused is kept")
		}
	})
}

func TestAnAnswerForATunnelThatWasReplacedChangesNothing(t *testing.T) {
	for name, change := range map[string]func(*keeperLab){
		"another tunnel": func(l *keeperLab) { l.at.tunnel = &liveTunnel{} },
		"no tunnel":      func(l *keeperLab) { l.at.tunnel = nil },
		"cancelled":      func(l *keeperLab) { l.endLocked() },
	} {
		l := newKeeperLab(t)
		before := l.at.tunnel
		l.answer = func(portClaim) (forwardedPort, portClaim, error) {
			change(l)
			return forwardedPort{47047, time.Minute}, canaryClaim, nil
		}
		l.sample()
		if l.asked != 1 || len(l.applied) != 0 || before.port.port != 0 || l.at.cfg.claim() != (portClaim{}) {
			t.Errorf("%s: asked %d times, rules %v, port %d", name, l.asked, l.applied, before.port.port)
		}
	}
}

func TestNothingEntersWhenItIsNotCertainWhoListens(t *testing.T) {
	for name, c := range map[string]struct {
		sockets string
		err     error
		web     string
		open    openPort
	}{
		"the app":                     {theApp, nil, "", fullyOpen},
		"nobody":                      {"", nil, "", openPort{}},
		"another program too":         {theApp + " tcp/127.0.0.1:47047/other", nil, "", openPort{}},
		"unreadable":                  {theApp, errors.New("unreadable"), "", openPort{}},
		"the web page of qBittorrent": {theApp, nil, "127.0.0.1:47047", openPort{}},
		"its page is on another port": {theApp, nil, "127.0.0.1:8081", fullyOpen},
	} {
		l := newKeeperLab(t)
		l.at.tunnel.port.port, l.at.cfg.QBittorrentAddress = 47047, c.web
		l.listeners = func() ([]listener, error) { return listenersOf(t, c.sockets), c.err }
		l.locked(func() {
			if got := l.openLocked(); got != c.open {
				t.Errorf("%s: %v, want %v", name, got, c.open)
			}
		})
	}
}

func TestQBittorrentIsTriedAgainAtOnceForTheUserAndLeftWithItsPort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newKeeperLab(t)
		l.at.cfg.QBittorrent = true
		l.networks = func() (ownNetworks, error) { return nil, errors.New("unreadable") } // no request leaves
		l.sample()
		l.sample() // now that there is a port
		if l.qbt == nil || l.qbt.state != qbtNoAnswer || !l.qbt.next.After(time.Now()) {
			t.Fatalf("first try: %+v", l.qbt)
		}
		l.locked(l.retryQBittorrentLocked)
		if !l.qbt.next.IsZero() {
			t.Errorf("not tried again: %+v", l.qbt)
		}
		l.locked(l.endLocked)
		if l.qbt != nil || l.at.tunnel.port.port != 0 {
			t.Errorf("given up: %+v, port %d", l.qbt, l.at.tunnel.port.port)
		}
		l.locked(l.retryQBittorrentLocked) // nothing to try
	})
}
