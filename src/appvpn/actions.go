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
)

// SignIn checks the credentials, saves them, blocks the apps already selected
// (kill switch) and connects.
func (m *Manager) SignIn(ctx context.Context, provider string, c Credentials) error {
	p, ok := m.providers[provider]
	if !ok {
		return ErrUnknownProvider
	}
	c.Token = strings.TrimSpace(c.Token)
	if err := p.Verify(ctx, c); err != nil {
		return err
	}
	m.mu.Lock()
	cfg := m.cfg
	if m.lost {
		// Which apps were selected is only known from the rules in place.
		uids, err := m.net.ruleUIDs()
		if err != nil {
			m.mu.Unlock()
			return fmt.Errorf("read the rules in place: %w", err)
		}
		log.Printf("settings lost: users %v keep their rules until their apps are selected again", uids)
		cfg.RecoveredUIDs = uids
	}
	cfg.Provider, cfg.Token, cfg.Conf = provider, c.Token, c.Conf
	if provider != ProviderNordVPN {
		cfg.Country, cfg.City = "", ""
	}
	if err := m.saveLocked(cfg); err != nil {
		m.mu.Unlock()
		return err
	}
	m.startOverLocked()
	m.failed = nil
	m.resolveAppsLocked()
	m.applyRulesLocked() // a failure is shown by the state, and retried
	m.mu.Unlock()
	m.connect()
	return nil
}

// SignOut removes the tunnel, the rules and the credentials: the app is
// back to the provider screen. ErrRulesRemain: signed out, but some rules
// could not be removed yet.
func (m *Manager) SignOut() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	cfg.Provider, cfg.Token, cfg.Conf, cfg.RecoveredUIDs = "", "", "", nil
	// Even without the saved settings: this removes the rules, whatever they are.
	if err := m.storeLocked(cfg); err != nil {
		return err
	}
	m.endAttemptLocked()
	m.startOverLocked()
	m.failed = nil
	m.status, m.leak = Status{State: StateDisconnected}, nil
	err := m.applyRulesLocked()
	m.tunnelDownLocked()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRulesRemain, err)
	}
	return nil
}

// SetLocation saves the country and city, then reconnects.
func (m *Manager) SetLocation(loc Location) error {
	loc.Country = strings.ToUpper(strings.TrimSpace(loc.Country))
	if len(loc.Country) > 3 || len(loc.City) > 100 {
		return ErrBadLocation
	}
	m.mu.Lock()
	cfg := m.cfg
	cfg.Country, cfg.City = loc.Country, loc.City
	err := m.saveLocked(cfg)
	if err == nil {
		m.startOverLocked()
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.connect()
	return nil
}

// Reconnect restarts the tunnel on a new server.
func (m *Manager) Reconnect() {
	m.mu.Lock()
	m.startOverLocked()
	m.serverFailedLocked(m.status.Server)
	m.mu.Unlock()
	m.connect()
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
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	if killSwitch != nil {
		cfg.KillSwitch = *killSwitch
	}
	if blockIPv6 != nil {
		cfg.BlockIPv6 = *blockIPv6
	}
	if err := m.saveLocked(cfg); err != nil {
		return err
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
	m.retest()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRulesFailed, err)
	}
	return nil
}

// retest runs the leak test again in the background, once the rules changed.
func (m *Manager) retest() {
	if m.ctx == nil {
		return // not started (tests)
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.LeakTest(m.ctx)
	}()
}

// Countries lists the current provider's locations (none for a file).
func (m *Manager) Countries(ctx context.Context) ([]Country, error) {
	m.mu.Lock()
	p, ok := m.providers[m.cfg.Provider]
	m.mu.Unlock()
	if !ok {
		return nil, nil
	}
	return p.Countries(ctx)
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
		return fmt.Errorf("save settings: %w", err)
	}
	m.cfg, m.lost = cfg, false
	return nil
}
