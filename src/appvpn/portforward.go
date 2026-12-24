//go:build linux

package appvpn

import (
	"context"
	"log"
	"net/netip"
	"time"
)

const (
	// portLife is how long a port stays open after the provider last accepted it:
	// it may then be someone else's.
	portLife       = 15 * time.Minute
	portAskTimeout = 90 * time.Second
)

// States of PortView.
const (
	portOff         = "off"
	portWaiting     = "waiting" // for the VPN
	portAsking      = "asking"
	portActive      = "active"
	portUnavailable = "unavailable" // this server forwards none
	portFailed      = "failed"
)

// PortView is the port forwarding as the window shows it.
type PortView struct {
	On    bool   `json:"on"`
	State string `json:"state"`
	Port  uint16 `json:"port,omitempty"` // when active
	App   string `json:"app,omitempty"`  // title of the chosen app that listens on it
	// Taken: a program that is not a chosen app uses it, so it is kept closed.
	Taken       bool            `json:"taken,omitempty"`
	Code        string          `json:"code,omitempty"`
	Error       string          `json:"error,omitempty"` // when failed
	QBittorrent QBittorrentView `json:"qbittorrent"`
}

// QBittorrentView is what App VPN does with the port in qBittorrent.
type QBittorrentView struct {
	On      bool   `json:"on"`
	Address string `json:"address"`
	State   string `json:"state"`
}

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

// endPortLocked also ends what is running in qBittorrent, for a port that is
// given up with its settings; with mu held.
func (m *Manager) endPortLocked() {
	m.tunnel.endPort()
	m.checkQBittorrentLocked(time.Now())
}

// elapsed is the time between two readings of the clock, the longer of the two
// that it has: the monotonic one stops while the NAS sleeps, the wall one may be
// set back.
func elapsed(from, to time.Time) time.Duration {
	return max(to.Sub(from), to.Round(0).Sub(from.Round(0)))
}

// portForwarderLocked is nil when the current provider forwards no port.
func (m *Manager) portForwarderLocked() portForwarder {
	f, _ := m.providers[m.cfg.Provider].(portForwarder)
	return f
}

// openPortLocked reads who listens on the port and returns what may enter; with
// mu held.
func (m *Manager) openPortLocked() openPort {
	if m.tunnel == nil || m.tunnel.port.port == 0 {
		return openPort{}
	}
	p := &m.tunnel.port
	list, err := m.listeners()
	if err != nil && !p.unread {
		log.Printf("port forwarding: closed, who listens cannot be read: %v", err)
	}
	p.use, p.unread = usersOf(list, netip.AddrPortFrom(m.tunnel.Address.Addr(), p.port), m.cfg.uidList()), err != nil
	switch web, werr := parseQBittorrentAddress(m.cfg.qbittorrentAddress()); {
	case err != nil:
		p.use = portUse{}
	case werr == nil && web.Port() == p.port:
		p.use = portUse{foreign: true} // the web interface of qBittorrent must never be reached
	}
	return p.use.open(p.port)
}

// portUseShownLocked is who listens on the port, as last read.
func (m *Manager) portUseShownLocked() portUse {
	if m.tunnel == nil || m.tunnel.port.use.foreign {
		return portUse{}
	}
	return m.tunnel.port.use
}

// checkPortLocked asks for the port when it is time, and gives it up when the
// provider has not accepted it for too long; with mu held. A failure changes
// nothing else than the port.
func (m *Manager) checkPortLocked(now time.Time) {
	defer m.checkQBittorrentLocked(now)
	t := m.tunnel
	if t == nil || !m.cfg.PortForward {
		return
	}
	p := &t.port
	if p.port != 0 && elapsed(p.bound, now) >= portLife {
		log.Print("port forwarding: closed, the provider has not renewed it")
		p.port, p.use = 0, portUse{}
	}
	f := m.portForwarderLocked()
	if f == nil || !t.routed || t.lost || !t.PortVia.IsValid() || m.status.State != StateConnected || p.cancel != nil || elapsed(p.next, now) < 0 {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	p.cancel = cancel
	cfg, tc := m.cfg, t.TunnelConfig
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		limited, stop := context.WithTimeout(ctx, portAskTimeout)
		defer stop()
		got, claim, err := f.forwardPort(limited, cfg.credentials(), tc, cfg.claim(), m.portDial, m.canTakePort)
		m.portAnswered(ctx, t, got, claim, err)
	}()
}

// portAnswered takes the answer to a request, unless its tunnel was replaced or
// the request was cancelled meanwhile.
func (m *Manager) portAnswered(ctx context.Context, t *liveTunnel, got forwardedPort, claim portClaim, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.tunnel != t {
		return
	}
	p, now := &t.port, time.Now()
	p.cancel = nil
	// A claim that changes along with an error: the provider refused the old one.
	refused := err != nil && claim != m.cfg.claim()
	if claim != m.cfg.claim() {
		cfg := m.cfg
		cfg.setClaim(claim)
		if serr := m.saveLocked(cfg); serr != nil {
			log.Printf("port forwarding: %v", serr)
			m.cfg = cfg // the port works until the next start
		}
	}
	if err != nil {
		if p.err == nil || p.err.Error() != err.Error() {
			log.Printf("port forwarding: %v", err)
		}
		p.err, p.next = err, now.Add(p.wait.next(err))
		if refused && p.port != 0 {
			log.Print("port forwarding: closed, the provider has refused it")
			p.port, p.use = 0, portUse{}
			m.applyRulesLocked() // a failure is shown by the state, and retried
			m.checkQBittorrentLocked(now)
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
		m.applyRulesLocked() // a failure is shown by the state, and retried
	}
}

// canTakePort reports whether the NAS can use this new port.
func (m *Manager) canTakePort(port uint16) bool {
	cfg := m.config()
	if web, err := parseQBittorrentAddress(cfg.qbittorrentAddress()); err == nil && web.Port() == port {
		return false // even if qBittorrent is stopped now
	}
	list, err := m.listeners()
	return err == nil && canTake(list, port, cfg.uidList())
}

// portViewLocked is nil when the provider forwards no port; with mu held.
func (m *Manager) portViewLocked() *PortView {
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
	case m.qbt == nil:
		v.QBittorrent.State = qbtSetting
	default:
		v.QBittorrent.State = m.qbt.state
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

// checkQBittorrentLocked gives the port to qBittorrent, then checks that it
// keeps it; with mu held. Without a port, or once turned off, qBittorrent keeps
// the last one.
func (m *Manager) checkQBittorrentLocked(now time.Time) {
	var want qbtSync
	if m.cfg.signedIn() && m.cfg.PortForward && m.cfg.QBittorrent && m.tunnel != nil && m.tunnel.port.port != 0 {
		if addr, err := parseQBittorrentAddress(m.cfg.qbittorrentAddress()); err == nil && addr.Port() != m.tunnel.port.port {
			want = qbtSync{addr: addr, port: m.tunnel.port.port, state: qbtSetting}
		}
	}
	if m.qbt != nil && (m.qbt.addr != want.addr || m.qbt.port != want.port) {
		if m.qbt.cancel != nil {
			m.qbt.cancel()
		}
		m.qbt = nil
	}
	if want.port == 0 {
		return
	}
	if m.qbt == nil {
		m.qbt = &want
	}
	q := m.qbt
	if q.cancel != nil || elapsed(q.next, now) < 0 {
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	q.cancel = cancel
	client := qbtClient{addr: q.addr, ready: func() error { return m.mayAskQBittorrent(q.addr) }}
	port := q.port
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		state := client.setPort(ctx, port)
		m.mu.Lock()
		defer m.mu.Unlock()
		if ctx.Err() != nil || m.qbt != q {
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
	}()
}

// mayAskQBittorrent is an error when the address is not the NAS's any more, or
// when what listens there does not belong to a chosen app.
func (m *Manager) mayAskQBittorrent(addr netip.AddrPort) error {
	own, err := m.networks()
	if err != nil || !own.ownAddress(addr.Addr()) {
		return errQBT(qbtNoAnswer)
	}
	list, err := m.listeners()
	if err != nil {
		return errQBT(qbtNoAnswer)
	}
	return mayAsk(list, addr, m.config().uidList())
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
		own, err := m.networks()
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
	if m.qbt != nil {
		m.qbt.next = time.Time{} // the user may have just started it
	}
	return nil
}
