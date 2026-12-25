//go:build linux

package appvpn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"
)

const (
	connectTimeout = time.Minute // for the provider's API alone
	handshakeWait  = 15 * time.Second
	// openVPNWait is longer: a TLS handshake, then the settings of the server. The
	// client gives up by itself after 25 s.
	openVPNWait   = 30 * time.Second
	handshakePoll = 500 * time.Millisecond
	// stableAfter is how long a tunnel must last to forget the past failures: one
	// that is lost sooner is retried after a delay.
	stableAfter = 3 * time.Minute
)

var (
	// errStale: a newer attempt, a sign-out or a stop ended this one, which must
	// not touch the tunnel any more.
	errStale       = errors.New("superseded by a newer connection")
	errNoHandshake = errors.New("the server does not answer")
	errTunnelLost  = errors.New("the tunnel was lost")
	// ErrTunnelKept: no server was found for a reconnection asked by the user, so
	// the tunnel in place stays.
	ErrTunnelKept = errors.New("the current connection is kept")
)

// connect (re)starts the tunnel in the background. The rules come first: with
// the kill switch, the apps are blocked while it connects.
func (m *Manager) connect() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.connectLocked()
}

// connectLocked is connect with mu held. A working tunnel stays, and stays
// connected, until the provider gave other servers. The channel then tells why
// it did not, if so: see keepTunnel. It is nil when there is no such tunnel.
func (m *Manager) connectLocked() <-chan error {
	if !m.cfg.signedIn() {
		return nil
	}
	if !m.applied {
		m.resolveAppsLocked()
		m.applyRulesLocked()
	}
	m.endAttemptLocked()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelAttempt = cancel
	m.attempts++
	var asked chan error
	if m.keepsTunnelLocked() {
		asked = make(chan error, 1)
	} else {
		m.status = Status{State: StateConnecting, Attempt: m.attempts}
		m.leak = nil
	}
	gen, cfg, failed := m.gen, m.cfg, slices.Clone(m.failed)
	m.wg.Go(func() {
		defer cancel()
		list, err := m.askProvider(ctx, cfg, failed)
		if asked != nil {
			if err != nil {
				if answer := m.keepTunnel(ctx, gen, err); answer != nil {
					asked <- answer
					close(asked)
					m.checkConnection(gen) // the ones that were running are dropped
					return
				}
			}
			close(asked)
		}
		if err == nil {
			err = m.tryServers(ctx, list, failed, gen)
		}
		if err != nil {
			m.attemptFailed(ctx, gen, err)
			return
		}
		m.checkConnection(gen)
	})
	return asked
}

// wait returns the answer of connectLocked, without mu held, or the error of ctx
// when it ends first: nobody waits for the answer any more. The attempt goes on.
func wait(ctx context.Context, asked <-chan error) error {
	if asked == nil {
		return nil
	}
	select {
	case err := <-asked:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// keepsTunnelLocked reports whether the tunnel in place still serves the apps;
// with mu held.
func (m *Manager) keepsTunnelLocked() bool {
	return m.tunnel != nil && m.tunnel.routed && !m.tunnel.lost
}

// keepTunnel ends an attempt that found no server and leaves the tunnel in
// place. It returns the answer: err, with ErrTunnelKept unless the tunnel was
// lost meanwhile (the monitor then replaces it). Nil: the attempt was ended.
func (m *Manager) keepTunnel(ctx context.Context, gen int, err error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(ctx, gen) {
		return nil
	}
	m.cancelAttempt, m.attempts = nil, 0
	m.watchKeptTunnelLocked()
	if m.status.State != StateConnected {
		log.Printf("connect: %v", err)
		return err
	}
	log.Printf("connect: %v: the current connection is kept", err)
	return fmt.Errorf("%w: %w", ErrTunnelKept, err)
}

// endAttemptLocked cancels the attempt that is running, if any: it changes
// nothing any more. With mu held.
func (m *Manager) endAttemptLocked() {
	m.gen++
	if m.cancelAttempt != nil {
		m.cancelAttempt()
		m.cancelAttempt = nil
	}
}

// currentLocked reports whether this attempt still owns the tunnel; with mu held.
func (m *Manager) currentLocked(ctx context.Context, gen int) bool {
	return gen == m.gen && ctx.Err() == nil
}

// startOverLocked forgets the past failures, after a change made by the user: the next ones are retried soon, and logged. With mu held.
func (m *Manager) startOverLocked() {
	m.attempts, m.connectErr = 0, ""
	m.backoff.reset()
}

// serverFailedLocked puts a server last for the next attempts; with mu held.
func (m *Manager) serverFailedLocked(tc TunnelConfig) {
	if id := tc.id(); id != "" && !slices.Contains(m.failed, id) {
		m.failed = append(m.failed, id)
	}
}

// tryServers tries the provider's servers in order. A server that does not answer
// is replaced by the next one; the rules stay in place.
func (m *Manager) tryServers(ctx context.Context, list []TunnelConfig, failed []string, gen int) error {
	fresh := func(tc TunnelConfig) bool { return !slices.Contains(failed, tc.id()) }
	if !slices.ContainsFunc(list, fresh) {
		failed = nil // all have failed: from now on, only the ones tried again go last
	}
	var err error
	for i, tc := range list[:min(len(list), maxCandidates)] {
		if err = m.tryServer(ctx, tc, i > 0, gen); !errors.Is(err, errNoHandshake) {
			break
		}
		m.mu.Lock()
		if m.currentLocked(ctx, gen) {
			if i == 0 {
				m.failed = failed
			}
			m.serverFailedLocked(tc)
		}
		m.mu.Unlock()
	}
	return err
}

// tryServer connects to one server. The apps are sent to the tunnel only once
// the server has answered. again: not the first server of this attempt.
func (m *Manager) tryServer(ctx context.Context, tc TunnelConfig, again bool, gen int) error {
	if err := m.install(ctx, tc, again, gen); err != nil {
		return err
	}
	st, err := m.waitHandshake(ctx, tc)
	if err != nil {
		return err
	}
	return m.route(ctx, st, gen)
}

func (m *Manager) askProvider(ctx context.Context, cfg Config, failed []string) ([]TunnelConfig, error) {
	p, ok := m.providers[cfg.Provider]
	if !ok {
		return nil, ErrUnknownProvider
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	list, err := p.Tunnels(ctx, cfg.credentials(), cfg.location(), failed)
	if err == nil && len(list) == 0 {
		err = ErrNoServer
	}
	return list, err
}

// install replaces the tunnel, without the routes that lead the apps to it.
func (m *Manager) install(ctx context.Context, tc TunnelConfig, again bool, gen int) error {
	// Locks in the usual order (mu, then netMu): a newer attempt or a sign-out
	// cannot slip in between the check and the tunnel change.
	m.mu.Lock()
	if !m.currentLocked(ctx, gen) {
		m.mu.Unlock()
		return errStale
	}
	if again {
		m.attempts++
	}
	m.status = Status{State: StateConnecting, Attempt: m.attempts, Server: tc.Server, Country: tc.Country, City: tc.City}
	m.leak, m.leaking = nil, false
	old := m.tunnel
	old.endPort()
	m.tunnel = &liveTunnel{TunnelConfig: tc}
	if m.open.port != 0 || old != nil && old.routed && !m.cfg.KillSwitch {
		m.applyRulesLocked() // the port is closed, the apps get their own resolver back meanwhile
	}
	m.netMu.Lock()
	defer m.netMu.Unlock()
	m.mu.Unlock()
	if err := m.net.tunnelUp(tc); err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	return nil
}

// waitHandshake returns the state of a new tunnel at its first handshake. No
// lock is held: the user can sign out or change the settings, and a stop does not
// wait.
func (m *Manager) waitHandshake(ctx context.Context, tc TunnelConfig) (tunnelState, error) {
	limit := handshakeWait
	if tc.OpenVPN != nil {
		limit = openVPNWait
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	poll := time.NewTicker(handshakePoll)
	defer poll.Stop()
	for {
		st, err := m.net.tunnelState()
		if err == nil && st.ended != nil {
			return st, st.ended
		}
		if err == nil && !st.handshake.IsZero() {
			return st, nil
		}
		select {
		case <-poll.C:
		case <-ctx.Done():
			if err != nil {
				return st, fmt.Errorf("%w: %w", errNoHandshake, err)
			}
			return st, errNoHandshake
		}
	}
}

// route sends the apps to the tunnel, whose server answered: connected.
func (m *Manager) route(ctx context.Context, st tunnelState, gen int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(ctx, gen) {
		return errStale
	}
	t := m.tunnel
	t.TunnelConfig = t.linked(st.link)
	m.netMu.Lock()
	err := m.net.routeTunnel(t.TunnelConfig)
	m.netMu.Unlock()
	if err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	now := time.Now()
	t.routed, t.since = true, now
	t.saw(st.handshake, now)
	m.applyRulesLocked()
	m.status = Status{State: StateConnected, Server: t.Server, Country: t.Country, City: t.City,
		DNS: t.DNS.String(), Since: now, Handshake: st.handshake}
	m.leak = nil                                    // of a test made while connecting
	m.cancelAttempt = nil                           // done
	m.attempts, m.connectErr, m.failed = 0, "", nil // the backoff: once it has lasted
	m.last = &LastTunnel{Server: t.Server, Country: t.Country, City: t.City}
	if m.cfg.asksFile() {
		m.last.Server = ""
	}
	m.speed.reset(now)
	log.Printf("connected to %s (%s)", t.Server, t.Endpoint)
	return nil
}

// attemptFailed shows the error, removes the tunnel and sets the time of the next
// attempt, unless this one was ended. The same error again is not logged.
func (m *Manager) attemptFailed(ctx context.Context, gen int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(ctx, gen) {
		return
	}
	m.cancelAttempt = nil
	if s := err.Error(); s != m.connectErr {
		m.connectErr = s
		log.Printf("connect: %s", s)
	}
	m.retryLaterLocked(time.Now(), err)
}

// retryLaterLocked removes the tunnel, shows the error and sets the time of the
// next attempt; with mu held. There is none for a provider that this version
// does not know: only the user, or an update, can change that.
func (m *Manager) retryLaterLocked(now time.Time, err error) {
	m.status = Status{State: StateError, Error: userMessage(err, m.cfg), Code: errorCode(err), Attempt: m.attempts}
	if !errors.Is(err, ErrUnknownProvider) {
		m.status.RetryAt = now.Add(m.backoff.next(err))
	}
	m.leak = nil // no verdict without its tunnel
	if m.tunnel != nil {
		m.leaking = false // it was about this one
	}
	m.tunnelDownLocked()
	m.applyRulesLocked()
}

// tunnelLostLocked gives up the tunnel in place, with mu held. True: reconnect
// now. A tunnel that did not last waits its turn, or a program that keeps
// removing it would have us ask the provider every 2 s.
func (m *Manager) tunnelLostLocked(now time.Time, err error) bool {
	if now.Sub(m.tunnel.since) >= stableAfter {
		m.backoff.reset()
		m.tunnel.lost = true
		m.leak = nil
		return true
	}
	m.retryLaterLocked(now, err)
	return false
}

// checkConnection looks up the tunnel's public IP, then runs the leak test.
func (m *Manager) checkConnection(gen int) {
	if ip := m.publicIP(m.ctx); ip != "" {
		m.mu.Lock()
		if gen == m.gen {
			m.status.PublicIP = ip
		}
		m.mu.Unlock()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retestLocked()
}
