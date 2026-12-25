//go:build linux

package appvpn

import (
	"context"
	"log"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	// portLife is how long a port stays open after the provider last accepted it:
	// it may then be someone else's.
	portLife       = 15 * time.Minute
	portAskTimeout = 90 * time.Second
)

// tunnelPort is the port of a tunnel: it ends with it. Changed with mu held.
type tunnelPort struct {
	port   uint16             // that the provider sends to the tunnel, 0 for none
	bound  time.Time          // last accepted by the provider
	next   time.Time          // next request; zero: now
	cancel context.CancelFunc // of the running request, nil when there is none
	wait   backoff
	err    error // of the last request
	// use is who listens on it, as last read. unread: it could not be, so closed.
	use    portUse
	unread bool
}

// endPort forgets the port and cancels its request, which changes nothing any
// more; with mu held. The rules are the caller's.
func (t *liveTunnel) endPort() {
	if t == nil {
		return
	}
	if t.port.cancel != nil {
		t.port.cancel()
	}
	t.port = tunnelPort{}
}

// portKeeper keeps the port of the tunnel in place, says what may enter by it, and
// gives it to qBittorrent. It changes no rule: the Manager applies them, asked by
// the portHost. It has no lock of its own: mu is the one of the Manager, which owns
// the tunnel, its port included. Methods ending in Locked are called with it held;
// the others take it, and never hold it during a request.
type portKeeper struct {
	mu        sync.Locker
	host      portHost
	listeners func() ([]listener, error)  // on the NAS
	networks  func() (ownNetworks, error) // of the NAS
	dial      *net.Dialer                 // to ask for a port

	qbt *qbtSync // nil: nothing to give to qBittorrent. Guarded by mu
}

// portHost is what a portKeeper needs of the Manager.
type portHost interface {
	portSettingLocked() portSetting
	// saveClaimLocked keeps what gives the same port again, saved or not.
	saveClaimLocked(portClaim)
	applyRulesLocked() error
	// background runs what the stop of App VPN waits for.
	background(func())
}

// portSetting is what the port depends on.
type portSetting struct {
	ctx       context.Context // ends with App VPN
	cfg       Config
	forwarder portForwarder // nil: the current provider forwards no port
	tunnel    *liveTunnel   // in place, nil for none
	connected bool          // the state shown
}

// portForwarderLocked is nil when the current provider forwards no port.
func (m *Manager) portForwarderLocked() portForwarder {
	f, _ := m.providers[m.cfg.Provider].(portForwarder)
	return f
}

// portSettingLocked, saveClaimLocked, applyRulesLocked and background are the
// portHost of m.ports; with mu held.
func (m *Manager) portSettingLocked() portSetting {
	return portSetting{ctx: m.ctx, cfg: m.cfg, forwarder: m.portForwarderLocked(), tunnel: m.tunnel, connected: m.status.State == StateConnected}
}

func (m *Manager) saveClaimLocked(claim portClaim) {
	cfg := m.cfg
	cfg.setClaim(claim)
	if err := m.saveLocked(cfg); err != nil {
		log.Printf("port forwarding: %v", err)
		m.cfg = cfg // the port works until the next start
	}
}

func (m *Manager) background(work func()) { m.wg.Go(work) }

func (k *portKeeper) config() Config {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.host.portSettingLocked().cfg
}

// endLocked ends the port and what is running in qBittorrent, for a port that is
// given up with its settings. The rules are the caller's.
func (k *portKeeper) endLocked() {
	k.host.portSettingLocked().tunnel.endPort()
	k.checkQBittorrentLocked(time.Now())
}

// elapsed is the time between two readings of the clock, the longer of the two
// that it has: the monotonic one stops while the NAS sleeps, the wall one may be
// set back.
func elapsed(from, to time.Time) time.Duration {
	return max(to.Sub(from), to.Round(0).Sub(from.Round(0)))
}

// openLocked reads who listens on the port and returns what may enter.
func (k *portKeeper) openLocked() openPort {
	at := k.host.portSettingLocked()
	if at.tunnel == nil || at.tunnel.port.port == 0 {
		return openPort{}
	}
	p := &at.tunnel.port
	list, err := k.listeners()
	if err != nil && !p.unread {
		log.Printf("port forwarding: closed, who listens cannot be read: %v", err)
	}
	p.use, p.unread = usersOf(list, netip.AddrPortFrom(at.tunnel.Address.Addr(), p.port), at.cfg.uidList()), err != nil
	switch web, werr := parseQBittorrentAddress(at.cfg.qbittorrentAddress()); {
	case err != nil:
		p.use = portUse{}
	case werr == nil && web.Port() == p.port:
		p.use = portUse{foreign: true} // the web interface of qBittorrent must never be reached
	}
	return p.use.open(p.port)
}

// useShownLocked is who listens on the port, as last read.
func (k *portKeeper) useShownLocked() portUse {
	at := k.host.portSettingLocked()
	if at.tunnel == nil || at.tunnel.port.use.foreign {
		return portUse{}
	}
	return at.tunnel.port.use
}

// checkLocked asks for the port when it is time, and gives it up when the
// provider has not accepted it for too long. A failure changes nothing else than
// the port.
func (k *portKeeper) checkLocked(now time.Time) {
	defer k.checkQBittorrentLocked(now)
	at := k.host.portSettingLocked()
	t := at.tunnel
	if t == nil || !at.cfg.PortForward {
		return
	}
	p := &t.port
	if p.port != 0 && elapsed(p.bound, now) >= portLife {
		log.Print("port forwarding: closed, the provider has not renewed it")
		p.port, p.use = 0, portUse{}
	}
	f := at.forwarder
	if f == nil || !t.routed || t.lost || !t.PortVia.IsValid() || !at.connected || p.cancel != nil || elapsed(p.next, now) < 0 {
		return
	}
	ctx, cancel := context.WithCancel(at.ctx)
	p.cancel = cancel
	cfg, tc := at.cfg, t.TunnelConfig
	k.host.background(func() {
		defer cancel()
		limited, stop := context.WithTimeout(ctx, portAskTimeout)
		defer stop()
		got, claim, err := f.forwardPort(limited, cfg.credentials(), tc, cfg.claim(), k.dial, k.canTakePort)
		k.answered(ctx, t, got, claim, err)
	})
}

// answered takes the answer to a request, unless its tunnel was replaced or
// the request was cancelled meanwhile.
func (k *portKeeper) answered(ctx context.Context, t *liveTunnel, got forwardedPort, claim portClaim, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	at := k.host.portSettingLocked()
	if ctx.Err() != nil || at.tunnel != t {
		return
	}
	p, now := &t.port, time.Now()
	p.cancel = nil
	// A claim that changes along with an error: the provider refused the old one.
	refused := err != nil && claim != at.cfg.claim()
	if claim != at.cfg.claim() {
		k.host.saveClaimLocked(claim)
	}
	if err != nil {
		if p.err == nil || p.err.Error() != err.Error() {
			log.Printf("port forwarding: %v", err)
		}
		p.err, p.next = err, now.Add(p.wait.next(err))
		if refused && p.port != 0 {
			log.Print("port forwarding: closed, the provider has refused it")
			p.port, p.use = 0, portUse{}
			k.host.applyRulesLocked() // a failure is shown by the state, and retried
			k.checkQBittorrentLocked(now)
		}
		return
	}
	if p.err != nil || p.port != got.Port {
		log.Print("port forwarding: the provider sends a port to this tunnel")
	}
	p.err, p.bound, p.next = nil, now, now.Add(got.Renew)
	p.wait.reset()
	if p.port != got.Port {
		p.port = got.Port
		k.host.applyRulesLocked() // a failure is shown by the state, and retried
	}
}

// canTakePort reports whether the NAS can use this new port.
func (k *portKeeper) canTakePort(port uint16) bool {
	cfg := k.config()
	if web, err := parseQBittorrentAddress(cfg.qbittorrentAddress()); err == nil && web.Port() == port {
		return false // even if qBittorrent is stopped now
	}
	list, err := k.listeners()
	return err == nil && canTake(list, port, cfg.uidList())
}

// viewLocked is nil when the provider forwards no port.
func (k *portKeeper) viewLocked() *PortView {
	at := k.host.portSettingLocked()
	if !at.cfg.signedIn() || at.forwarder == nil {
		return nil
	}
	v := &PortView{On: at.cfg.PortForward, QBittorrent: QBittorrentView{On: at.cfg.QBittorrent, Address: at.cfg.qbittorrentAddress()}}
	t := at.tunnel
	switch {
	case !v.On:
		v.State = portOff
	case t == nil || !t.routed || t.lost || !at.connected:
		v.State = portWaiting
	case t.port.port != 0:
		v.State, v.Port, v.Taken = portActive, t.port.port, t.port.use.foreign
	case !t.PortVia.IsValid():
		v.State = portUnavailable
	case t.port.err != nil:
		v.State, v.Code, v.Error = portFailed, errorCode(t.port.err), portMessage(t.port.err, at.cfg)
	default:
		v.State = portAsking
	}
	web, webErr := parseQBittorrentAddress(v.QBittorrent.Address)
	switch {
	case !v.QBittorrent.On:
		v.QBittorrent.State = qbtOff
	case v.State != portActive, webErr == nil && web.Port() == v.Port:
		v.QBittorrent.State = qbtWaiting
	case k.qbt == nil:
		v.QBittorrent.State = qbtSetting
	default:
		v.QBittorrent.State = k.qbt.state
	}
	return v
}

// qbtSync gives one port to the qBittorrent of one address. Replaced when either
// changes.
type qbtSync struct {
	addr   netip.AddrPort
	port   uint16
	state  string
	next   time.Time          // next try; zero: now
	cancel context.CancelFunc // of the running try, nil when there is none
}

// checkQBittorrentLocked gives the port to qBittorrent, then checks that it keeps
// it. Without a port, or once turned off, qBittorrent keeps the last one.
func (k *portKeeper) checkQBittorrentLocked(now time.Time) {
	at := k.host.portSettingLocked()
	var want qbtSync
	if at.cfg.signedIn() && at.cfg.PortForward && at.cfg.QBittorrent && at.tunnel != nil && at.tunnel.port.port != 0 {
		if addr, err := parseQBittorrentAddress(at.cfg.qbittorrentAddress()); err == nil && addr.Port() != at.tunnel.port.port {
			want = qbtSync{addr: addr, port: at.tunnel.port.port, state: qbtSetting}
		}
	}
	if k.qbt != nil && (k.qbt.addr != want.addr || k.qbt.port != want.port) {
		if k.qbt.cancel != nil {
			k.qbt.cancel()
		}
		k.qbt = nil
	}
	if want.port == 0 {
		return
	}
	if k.qbt == nil {
		k.qbt = &want
	}
	q := k.qbt
	if q.cancel != nil || elapsed(q.next, now) < 0 {
		return
	}
	ctx, cancel := context.WithCancel(at.ctx)
	q.cancel = cancel
	client := qbtClient{addr: q.addr, ready: func() error { return k.mayAskQBittorrent(q.addr) }}
	port := q.port
	k.host.background(func() {
		defer cancel()
		state := client.setPort(ctx, port)
		k.mu.Lock()
		defer k.mu.Unlock()
		if ctx.Err() != nil || k.qbt != q {
			return
		}
		if state != q.state {
			log.Printf("port in qBittorrent: %s", state)
		}
		wait := qbtRetry
		if state == qbtSet {
			wait = qbtCheck
		}
		q.state, q.next, q.cancel = state, time.Now().Add(wait), nil
	})
}

// retryQBittorrentLocked tries again at the next sample: the user may have just
// started it.
func (k *portKeeper) retryQBittorrentLocked() {
	if k.qbt != nil {
		k.qbt.next = time.Time{}
	}
}

// mayAskQBittorrent is an error when the address is not the NAS's any more, or
// when what listens there does not belong to a chosen app.
func (k *portKeeper) mayAskQBittorrent(addr netip.AddrPort) error {
	own, err := k.networks()
	if err != nil || !own.ownAddress(addr.Addr()) {
		return errQBT(qbtNoAnswer)
	}
	list, err := k.listeners()
	if err != nil {
		return errQBT(qbtNoAnswer)
	}
	return mayAsk(list, addr, k.config().uidList())
}

// SetQBittorrent turns on or off what App VPN does in qBittorrent, at this address
// (nil: unchanged). It is tried at the next sample: qBittorrent may be stopped.
func (m *Manager) SetQBittorrent(on bool, address *string) error {
	saved := ""
	if address != nil {
		addr, err := parseQBittorrentAddress(*address)
		if err != nil {
			return err
		}
		own, err := m.ports.networks()
		if err != nil {
			return err
		}
		if !own.ownAddress(addr.Addr()) {
			return errAddressAway
		}
		saved = addr.String()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.portForwarderLocked() == nil || !m.cfg.PortForward {
		return errBadRequest
	}
	cfg := m.cfg
	cfg.QBittorrent = on
	if address != nil {
		cfg.QBittorrentAddress = saved
	}
	if err := m.saveLocked(cfg); err != nil {
		return err
	}
	m.ports.retryQBittorrentLocked()
	return nil
}
