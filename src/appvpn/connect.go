//go:build linux

package appvpn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"
)

const (
	connectTimeout = time.Minute // for the provider's API alone
	retryDelay     = time.Minute
	handshakeWait  = 15 * time.Second
	handshakePoll  = 500 * time.Millisecond
)

var (
	// errStale: a newer attempt, a sign-out or a stop ended this one, which must
	// not touch the tunnel any more.
	errStale       = errors.New("superseded by a newer connection")
	errNoHandshake = errors.New("the server does not answer")
)

// connect (re)starts the tunnel in the background. The rules come first: with
// the kill switch, the apps are blocked while it connects.
func (m *Manager) connect() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.cfg.signedIn() {
		return
	}
	if !m.applied {
		m.resolveAppsLocked()
		m.applyRulesLocked()
	}
	m.endAttemptLocked()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelAttempt = cancel
	m.attempts++
	m.status = Status{State: StateConnecting, Attempt: m.attempts}
	m.leak = nil
	gen, cfg, avoid := m.gen, m.cfg, m.avoid
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		err := m.attempt(ctx, cfg, avoid, gen)
		if err != nil {
			m.attemptFailed(ctx, gen, err)
			return
		}
		m.checkConnection(gen)
	}()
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

// attempt connects to a server. The apps are sent to the tunnel only once the
// server has answered.
func (m *Manager) attempt(ctx context.Context, cfg Config, avoid string, gen int) error {
	tc, err := m.askProvider(ctx, cfg, avoid)
	if err != nil {
		return err
	}
	if err := m.install(ctx, tc, gen); err != nil {
		return err
	}
	handshake, err := m.waitHandshake(ctx)
	if err != nil {
		return err
	}
	return m.route(ctx, handshake, gen)
}

func (m *Manager) askProvider(ctx context.Context, cfg Config, avoid string) (TunnelConfig, error) {
	p, ok := m.providers[cfg.Provider]
	if !ok {
		return TunnelConfig{}, ErrUnknownProvider
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	return p.Tunnel(ctx, cfg.credentials(), cfg.location(), avoid)
}

// install replaces the tunnel, without the routes that lead the apps to it.
func (m *Manager) install(ctx context.Context, tc TunnelConfig, gen int) error {
	// Locks in the usual order (mu, then netMu): a newer attempt or a sign-out
	// cannot slip in between the check and the tunnel change.
	m.mu.Lock()
	if !m.currentLocked(ctx, gen) {
		m.mu.Unlock()
		return errStale
	}
	m.status.Server, m.status.Country, m.status.City = tc.Server, tc.Country, tc.City
	old := m.tunnel
	m.tunnel = &liveTunnel{TunnelConfig: tc}
	if old != nil && old.routed && !m.cfg.KillSwitch {
		m.applyRulesLocked() // the apps get their own resolver back meanwhile
	}
	m.netMu.Lock()
	defer m.netMu.Unlock()
	m.mu.Unlock()
	if err := m.net.tunnelUp(tc); err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	return nil
}

// waitHandshake returns the first handshake of a new tunnel. No lock is held:
// the user can sign out or change the settings, and a stop does not wait.
func (m *Manager) waitHandshake(ctx context.Context) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeWait)
	defer cancel()
	poll := time.NewTicker(handshakePoll)
	defer poll.Stop()
	for {
		st, err := m.net.tunnelState()
		if err == nil && !st.handshake.IsZero() {
			return st.handshake, nil
		}
		select {
		case <-poll.C:
		case <-ctx.Done():
			if err != nil {
				return time.Time{}, fmt.Errorf("%w: %w", errNoHandshake, err)
			}
			return time.Time{}, errNoHandshake
		}
	}
}

// route sends the apps to the tunnel, whose server answered: connected.
func (m *Manager) route(ctx context.Context, handshake time.Time, gen int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(ctx, gen) {
		return errStale
	}
	m.netMu.Lock()
	err := m.net.routeTunnel()
	m.netMu.Unlock()
	if err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	now, t := time.Now(), m.tunnel
	t.routed = true
	t.saw(handshake, now)
	m.applyRulesLocked()
	m.status = Status{State: StateConnected, Server: t.Server, Country: t.Country, City: t.City,
		DNS: t.DNS.String(), Since: now, Handshake: handshake}
	m.cancelAttempt = nil // done
	m.avoid, m.attempts = "", 0
	m.speed.reset(now)
	log.Printf("connected to %s (%s)", t.Server, t.Endpoint)
	return nil
}

// attemptFailed shows the error and removes the tunnel, unless the attempt was
// ended.
func (m *Manager) attemptFailed(ctx context.Context, gen int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(ctx, gen) {
		return
	}
	m.cancelAttempt = nil
	log.Printf("connect: %v", err)
	m.status = Status{State: StateError, Error: userMessage(err), Attempt: m.attempts}
	m.retryAt = time.Now().Add(retryDelay)
	m.tunnelDownLocked()
	m.applyRulesLocked()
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
	m.leakTest(m.ctx)
}
