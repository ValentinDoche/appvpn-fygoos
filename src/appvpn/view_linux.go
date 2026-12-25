package appvpn

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// heldLimit is how long the lock may be held before GET /api/state stops vouching
// for the last published state. The window reads it every 2 s and stops trusting
// what it shows after 3 failed reads: 7 to 9 s after the lock was taken. Waiting for
// the lock instead, it would take 8 to 10 s. See tests/ui/held.test.mjs.
const heldLimit = 3 * time.Second

// errStateTooOld: a change has been running for longer than heldLimit. The state
// from before it may not be true any more.
var errStateTooOld = errors.New("the state is being changed for too long")

// stateLock is the lock of a Manager. Unlock first publishes what the window
// shows, so no change can be forgotten: a View that starts after a locked section
// sees it, and one that starts during it sees the state before it.
type stateLock struct {
	mu      sync.Mutex
	publish func()                    // with the lock held; it waits for nothing
	since   atomic.Pointer[time.Time] // when the lock was taken, nil while it is free
}

func (l *stateLock) Lock() {
	l.mu.Lock()
	now := time.Now()
	l.since.Store(&now)
}

func (l *stateLock) Unlock() {
	defer l.mu.Unlock() // even after a panic
	defer l.since.Store(nil)
	l.publish()
}

// heldTooLong reports whether the lock has been held for heldLimit or more. It
// needs no lock.
func (l *stateLock) heldTooLong() bool {
	since := l.since.Load()
	return since != nil && time.Since(*since) >= heldLimit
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

// CurrentView is View, or errStateTooOld when a change has been running for too
// long to say that the state before it is still true.
func (m *Manager) CurrentView() (View, error) {
	v := m.View()
	if m.mu.heldTooLong() {
		return View{}, errStateTooOld
	}
	return v, nil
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
