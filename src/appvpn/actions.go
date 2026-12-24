//go:build linux

package appvpn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
)

// Errors for requests the UI should not send.
var (
	ErrBadLocation = errors.New("bad location")
	ErrUnknownApp  = errors.New("unknown app")
	ErrSignInFirst = errors.New("the saved settings cannot be read: sign in first")
	ErrDockerApp   = errors.New("Docker apps cannot use the VPN")
	// The change is saved, and the periodic check applies it again.
	ErrRulesFailed = errors.New("the network rules could not be applied")
	ErrRulesRemain = errors.New("the network rules could not all be removed")
	errNotSaved    = errors.New("save settings")
)

// providerError is a request that a provider refused or did not answer: its
// sentence names the provider that was asked, not the current one.
type providerError struct {
	provider string
	err      error
}

func (e *providerError) Error() string { return e.err.Error() }
func (e *providerError) Unwrap() error { return e.err }

// SignIn checks the credentials, saves them, blocks the apps already selected
// (kill switch) and connects.
func (m *Manager) SignIn(ctx context.Context, provider string, c Credentials) error {
	p, ok := m.providers[provider]
	if !ok {
		return ErrUnknownProvider
	}
	// Never the password: a space may be part of it.
	c.Token, c.Username, c.Key = strings.TrimSpace(c.Token), strings.TrimSpace(c.Username), strings.TrimSpace(c.Key)
	c = m.config().completed(provider, c)
	if err := p.Verify(ctx, c); err != nil {
		return &providerError{provider, err}
	}
	return m.useCredentials(provider, c)
}

// useCredentials is SignIn once the provider accepted c.
func (m *Manager) useCredentials(provider string, c Credentials) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	if m.lost {
		// Which apps were selected is only known from the rules in place and from the
		// block of the start.
		uids, err := m.lostUIDsLocked()
		if err != nil {
			return err
		}
		log.Printf("settings lost: users %v keep their rules until their apps are selected again", uids)
		cfg.RecoveredUIDs = uids
	}
	cfg = cfg.withCredentials(provider, c)
	other := cfg.Provider != m.cfg.Provider || cfg.credentials() != m.cfg.credentials()
	if err := m.saveLocked(cfg); err != nil {
		m.forgetSessionsLocked()
		return err
	}
	if m.tunnel != nil && other {
		m.tunnel.lost = true // it belongs to the old account
		m.endPortLocked()
	}
	if other {
		m.last, m.lastLeak = nil, nil
	}
	m.startOverLocked()
	m.failed = nil
	m.resolveAppsLocked()
	m.applyRulesLocked() // a failure is shown by the state, and retried
	m.connectLocked()
	m.forgetSessionsLocked()
	return nil
}

// forgetSessionsLocked drops what the providers keep in memory for other
// credentials than the current ones; with mu held. After the end of the running
// attempt, which could bring it back.
func (m *Manager) forgetSessionsLocked() {
	for _, p := range m.providers {
		if p, ok := p.(interface{ forget(keep Credentials) }); ok {
			p.forget(m.cfg.credentials())
		}
	}
}

// SignOut removes the tunnel, the rules and the credentials: the app is
// back to the provider screen. ErrRulesRemain: signed out, but some rules
// could not be removed yet.
func (m *Manager) SignOut() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg.withoutCredentials()
	cfg.RecoveredUIDs = nil
	// Even without the saved settings: this removes the rules, whatever they are.
	if err := m.storeLocked(cfg); err != nil {
		return err
	}
	m.endAttemptLocked()
	m.endPortLocked() // before the token is forgotten: its request could bring it back
	m.forgetSessionsLocked()
	m.startOverLocked()
	m.failed = nil
	m.status, m.leak = Status{State: StateDisconnected}, nil
	m.last, m.lastLeak, m.leaking = nil, nil, false
	err := m.applyRulesLocked()
	m.tunnelDownLocked()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRulesRemain, err)
	}
	log.Print("signed out: network rules removed")
	return nil
}

// SetLocation saves the country and city, then reconnects. ErrTunnelKept: saved,
// but no server was found there now. The end of ctx ends the wait for the answer,
// neither the change nor the attempt.
func (m *Manager) SetLocation(ctx context.Context, loc Location) error {
	loc.Country = strings.ToUpper(strings.TrimSpace(loc.Country))
	if len(loc.Country) > 3 || len(loc.City) > 100 {
		return ErrBadLocation
	}
	asked, err := m.connectTo(loc)
	if err != nil {
		return err
	}
	return wait(ctx, asked)
}

// connectTo saves the location and starts to connect there. The channel is the
// one of connectLocked.
func (m *Manager) connectTo(loc Location) (<-chan error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	cfg.Country, cfg.City = loc.Country, loc.City
	if err := m.saveLocked(cfg); err != nil {
		return nil, err
	}
	m.startOverLocked()
	return m.connectLocked(), nil
}

// Reconnect restarts the tunnel on a new server. ErrTunnelKept: none was found.
// The end of ctx ends the wait for the answer, not the attempt.
func (m *Manager) Reconnect(ctx context.Context) error {
	return wait(ctx, m.connectElsewhere())
}

// connectElsewhere starts to connect to another server than the current one. The
// channel is the one of connectLocked.
func (m *Manager) connectElsewhere() <-chan error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.startOverLocked()
	if m.tunnel != nil && m.status.Server != "" { // not one that is already being replaced
		m.serverFailedLocked(m.tunnel.TunnelConfig)
	}
	return m.connectLocked()
}

// SetApp turns the VPN on or off for an installed app.
func (m *Manager) SetApp(name string, on bool) error {
	apps, err := listApps(m.opts.AppsDir, m.opts.AppName)
	if err != nil && on {
		return err
	}
	var app *App
	for _, a := range apps {
		if a.Name == name {
			app = &a
		}
	}
	switch {
	case on && app == nil:
		return fmt.Errorf("%s: %w", name, ErrUnknownApp)
	case on && app.Docker:
		return fmt.Errorf("%s: %w", name, ErrDockerApp)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg.withApp(name, on)
	if app != nil {
		cfg = cfg.withoutRecovered(app.UID)
	}
	if err := m.saveLocked(cfg); err != nil {
		return err
	}
	m.resolveAppsLocked()
	return m.rulesChangedLocked()
}

// SetOptions changes the kill switch or the IPv6 block (nil: unchanged).
func (m *Manager) SetOptions(killSwitch, blockIPv6 *bool) error {
	return m.changeOptions(killSwitch, blockIPv6, nil)
}

// SetPortForward turns the port forwarding on or off. Off, the port is closed at
// once and forgotten: the next one is another. The tunnel stays.
func (m *Manager) SetPortForward(on bool) error { return m.changeOptions(nil, nil, &on) }

// changeOptions saves all the changes at once (nil: unchanged), then applies them.
func (m *Manager) changeOptions(killSwitch, blockIPv6, portForward *bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if portForward != nil && m.portForwarderLocked() == nil {
		return errBadRequest
	}
	cfg := m.cfg
	if killSwitch != nil {
		cfg.KillSwitch = *killSwitch
	}
	if blockIPv6 != nil {
		cfg.BlockIPv6 = *blockIPv6
	}
	if portForward != nil {
		cfg.PortForward = *portForward
		if !*portForward {
			cfg.setClaim(portClaim{})
		}
	}
	if err := m.saveLocked(cfg); err != nil {
		return err
	}
	if !cfg.PortForward {
		m.endPortLocked()
	}
	if killSwitch == nil && blockIPv6 == nil {
		// The port alone: the tests of the apps stay valid. On, it is asked at the
		// next sample.
		if cfg.PortForward || m.open.port == 0 && m.rulesErr == nil {
			return nil
		}
		if err := m.applyRulesLocked(); err != nil {
			return fmt.Errorf("%w: %w", ErrRulesFailed, err)
		}
		return nil
	}
	return m.rulesChangedLocked()
}

// rulesChangedLocked applies a saved change; with mu held. Signed out, there is
// nothing to apply before the sign-in.
func (m *Manager) rulesChangedLocked() error {
	if !m.cfg.signedIn() {
		return nil
	}
	m.leak = nil
	err := m.applyRulesLocked()
	m.retestLocked()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRulesFailed, err)
	}
	return nil
}

// retestLocked runs the leak test again in the background, once the running one
// is over; with mu held. One that waits already will see the latest state.
func (m *Manager) retestLocked() {
	if m.ctx == nil || m.retesting {
		return // no context: not started (tests)
	}
	m.retesting = true
	m.wg.Go(func() {
		ready := m.takeLeakSlot(m.ctx)
		m.mu.Lock()
		m.retesting = false
		m.mu.Unlock()
		if ready {
			defer m.freeLeakSlot()
			m.runLeakTest(m.ctx, m.probes)
		}
	})
}

// Countries lists the current provider's locations (none for a file).
func (m *Manager) Countries(ctx context.Context) ([]Country, error) {
	m.mu.Lock()
	provider := m.cfg.Provider
	m.mu.Unlock()
	p, ok := m.providers[provider]
	if !ok {
		return nil, nil
	}
	list, err := p.Countries(ctx)
	if err != nil {
		return nil, &providerError{provider, err}
	}
	return list, nil
}

// countriesMessage turns the error of Countries into a sentence. The user may
// have signed out meanwhile.
func (m *Manager) countriesMessage(err error) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	text := askedConfig(err, m.cfg).providerName() + " did not send the list."
	if m.status.State == StateConnected {
		return text + " Your current connection is not affected."
	}
	return text + " Check the internet connection of your NAS, or try again later."
}

func (m *Manager) config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// saveLocked saves and uses cfg; with mu held. Without the saved settings,
// only a sign-in is accepted: anything else would remove the rules in place.
func (m *Manager) saveLocked(cfg Config) error {
	if m.lost && !cfg.signedIn() {
		return ErrSignInFirst
	}
	return m.storeLocked(cfg)
}

func (m *Manager) storeLocked(cfg Config) error {
	if err := cfg.save(m.opts.StateDir); err != nil {
		return fmt.Errorf("%w: %w", errNotSaved, err)
	}
	m.cfg, m.lost = cfg, false
	m.saveBootBlockLocked()
	return nil
}
