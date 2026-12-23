//go:build linux

package appvpn

// What stands between the apps and the home connection, in one word. It is
// decided here only, never in the window.
const (
	protectionProtected  = "protected"
	protectionBlocked    = "blocked"
	protectionExposed    = "exposed"    // they use the home connection
	protectionConnecting = "connecting" // overall only: blocked meanwhile
	protectionNone       = "none"       // overall only: no app uses the VPN
	protectionUnknown    = "unknown"    // the rules may not be in place

	protectionOff         = "off" // apps only, like the next two
	protectionStopped     = "stopped"
	protectionUnsupported = "unsupported"
)

// protectionFacts are what the word depends on, the same for every app.
type protectionFacts struct {
	state      string // of the VPN: StateConnected...
	killSwitch bool
	rules      bool // the rules of the current settings are in place
	signedOut  bool // no rule is needed
	leaking    bool // a leak test proved a leak, and none passed since
	apps       int  // chosen, or recovered from the rules
	users      int  // of these apps, that the rules cover
}

// overall is the word for the dot and the banner. Whatever is not certain is
// unknown, never protected.
func (f protectionFacts) overall() string {
	switch {
	case !f.rules:
		return protectionUnknown
	case f.apps == 0:
		return protectionNone
	case f.users == 0:
		return protectionUnknown // no rule is about them
	case f.killSwitch && !f.leaking && f.state == StateConnecting:
		return protectionConnecting
	}
	return f.covered()
}

// covered is the word for an app that the rules cover.
func (f protectionFacts) covered() string {
	switch {
	case f.leaking:
		return protectionExposed // one app was tested: the others follow the same rules
	case f.state == StateConnected:
		return protectionProtected
	case f.killSwitch:
		return protectionBlocked
	}
	return protectionExposed
}

// app is the word for one app.
func (f protectionFacts) app(a AppView) string {
	switch {
	case a.Docker:
		return protectionUnsupported
	case !a.Selected && !a.Recovered, f.signedOut && f.rules:
		return protectionOff
	case a.Selected && !a.Missing && !a.Running:
		return protectionStopped
	case !f.rules || a.UID == 0:
		return protectionUnknown
	}
	return f.covered()
}

// protectionLocked reads the facts; with mu held.
func (m *Manager) protectionLocked() protectionFacts {
	f := protectionFacts{state: m.status.State, killSwitch: m.cfg.KillSwitch, leaking: m.leaking, users: len(m.cfg.uidList())}
	if m.cfg.signedIn() {
		f.rules, f.apps = m.applied && m.rulesErr == nil, len(m.cfg.Apps)+len(m.cfg.RecoveredUIDs)
	} else {
		f.signedOut, f.rules = true, !m.lost && m.rulesErr == nil
	}
	return f
}
