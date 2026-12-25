package appvpn

import (
	"maps"
	"slices"
	"sync"
)

// stateLock is the lock of a Manager. Unlock first publishes what the window
// shows, so no change can be forgotten: a View that starts after a locked section
// sees it, and one that starts during it sees the state before it.
type stateLock struct {
	mu      sync.Mutex
	publish func() // with the lock held; it waits for nothing
}

func (l *stateLock) Lock() { l.mu.Lock() }

func (l *stateLock) Unlock() {
	defer l.mu.Unlock() // even after a panic
	l.publish()
}

// shownState is what View needs of a Manager, copied at the end of each locked
// section. Never changed once published, and nothing in it is shared with the
// live state.
type shownState struct {
	view View // without Apps, nor what depends on them
	// The apps are read again by each View.
	chosen   Config // Apps, AppUIDs and RecoveredUIDs alone: no secret
	facts    protectionFacts
	portUser int // who listens on the open port, 0 for none
}

// View returns the current state. It never waits for mu, which may be held during
// a network command: it then returns the state before the running change.
func (m *Manager) View() View {
	// When the folder cannot be read, the selected apps are still shown.
	apps, _ := listApps(m.opts.AppsDir, m.opts.AppName)
	s, testing := m.lastShown()
	v := s.view
	v.LeakRunning = v.LeakRunning || testing
	v.Apps = appViews(s.chosen, apps, s.facts)
	if v.PortForward != nil && v.PortForward.State == portActive && s.portUser != 0 {
		p := *v.PortForward // the published one never changes
		p.App = titleOfUser(v.Apps, s.portUser)
		v.PortForward = &p
	}
	return v
}

// lastShown returns the last published state, and whether a leak test was running
// at a moment when it was the last one: a test that has ended always comes with its
// result.
func (m *Manager) lastShown() (*shownState, bool) {
	for {
		s := m.shown.Load()
		testing := m.leaks.running()
		if m.shown.Load() == s {
			return s, testing
		}
	}
}

// publishLocked makes the current state the one that View shows; with mu held, by
// stateLock.
func (m *Manager) publishLocked() {
	v := View{
		SignedIn: m.cfg.signedIn(), Provider: m.cfg.Provider, Status: m.status,
		Country: m.cfg.Country, City: m.cfg.City,
		KillSwitch: m.cfg.KillSwitch, BlockIPv6: m.cfg.BlockIPv6, IPv6Blocked: m.cfg.ipv6Blocked(), RulesFailed: m.rulesErr != nil,
		Speed: make([][2]int64, 0, len(m.speed.samples)), Leak: copied(m.leaks.result),
		LastLeak: copied(m.leaks.last), LeakRunning: m.leaks.waiting,
		Version: m.version, Account: m.cfg.account(), Last: copied(m.last),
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
	v.PortForward = m.ports.viewLocked()
	for _, s := range m.speed.samples {
		v.Speed = append(v.Speed, [2]int64{int64(s.Down), int64(s.Up)})
	}
	if m.status.State == StateConnected {
		v.TotalDown, v.TotalUp = m.speed.rx-m.speed.rx0, m.speed.tx-m.speed.tx0
	}
	m.shown.Store(&shownState{
		view: v, facts: facts, portUser: m.ports.useShownLocked().uid,
		chosen: Config{Apps: slices.Clone(m.cfg.Apps), AppUIDs: maps.Clone(m.cfg.AppUIDs), RecoveredUIDs: slices.Clone(m.cfg.RecoveredUIDs)},
	})
}

// copied returns a copy of what p points to, nil for nil.
func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

// protectionLocked reads the facts; with mu held.
func (m *Manager) protectionLocked() protectionFacts {
	f := protectionFacts{state: m.status.State, killSwitch: m.cfg.KillSwitch, leaking: m.leaks.proven, users: len(m.cfg.uidList())}
	if m.cfg.signedIn() {
		f.rules, f.apps = m.applied && m.rulesErr == nil, len(m.cfg.Apps)+len(m.cfg.RecoveredUIDs)
	} else {
		f.signedOut, f.rules = true, !m.lost && m.rulesErr == nil
	}
	return f
}
