//go:build linux

package appvpn

import (
	"slices"
	"sort"
)

// AppView is an app in the UI.
type AppView struct {
	App
	Selected bool `json:"selected"`
	// Recovered: not selected since the settings were lost, still protected.
	Recovered bool `json:"recovered,omitempty"`
	// Protection: protected, blocked, exposed, unknown, off, stopped or unsupported.
	Protection string `json:"protection"`
}

// Account is the sign-in as the window may show it.
type Account struct {
	Provider string   `json:"provider"`
	Sign     signKind `json:"sign"`               // token, file, key, login or file_login; "" for a provider we don't know
	Username string   `json:"username,omitempty"` // of a login. The password is never sent
	TokenEnd string   `json:"tokenEnd,omitempty"` // last 4 characters of a long token
	FileName string   `json:"fileName,omitempty"`
}

// minShownToken: the end of a shorter token would say too much of it.
const minShownToken = 32

// account is nil when signed out.
func (c Config) account() *Account {
	if !c.signedIn() {
		return nil
	}
	a := &Account{Provider: c.Provider, Sign: findProvider(c.Provider).sign}
	switch a.Sign { // nothing of a key or a password
	case signLogin:
		a.Username = c.Username
	case signFile:
		a.FileName = c.ConfName
	case signFileLogin: // the login may be saved though the file needs none
		a.FileName, a.Username = c.ConfName, c.Username
	case signToken:
		if r := []rune(c.Token); len(r) >= minShownToken {
			a.TokenEnd = string(r[len(r)-4:])
		}
	}
	return a
}

// View is everything the UI shows, from GET /api/state.
type View struct {
	Version  string   `json:"version"` // of the package
	SignedIn bool     `json:"signedIn"`
	Account  *Account `json:"account,omitempty"`
	// Protection: protected, blocked, exposed, connecting, none or unknown.
	Protection string      `json:"protection"`
	Last       *LastTunnel `json:"last,omitempty"`
	Provider   string      `json:"provider"`
	// ProviderName is the one to show, while signed in.
	ProviderName string `json:"providerName,omitempty"`
	// Providers are the choices of the sign-in page, while signed out.
	Providers  []ProviderChoice `json:"providers,omitempty"`
	Status     Status           `json:"status"`
	Country    string           `json:"country"`
	City       string           `json:"city"`
	KillSwitch bool             `json:"killSwitch"`
	BlockIPv6  bool             `json:"blockIPv6"`
	// IPv6Blocked: in effect, by the option or by the kill switch.
	IPv6Blocked bool        `json:"ipv6Blocked"`
	Apps        []AppView   `json:"apps"`
	Speed       [][2]int64  `json:"speed"` // [down, up] bytes/s, oldest first
	TotalDown   uint64      `json:"totalDown"`
	TotalUp     uint64      `json:"totalUp"`
	Leak        *LeakResult `json:"leak"`
	LastLeak    *LastLeak   `json:"lastLeak,omitempty"`
	LeakRunning bool        `json:"leakRunning"` // or about to run
	// RulesFailed: the network rules could not be applied (the protection may be
	// incomplete) or, signed out, removed (apps may stay blocked).
	RulesFailed bool `json:"rulesFailed"`
	// PortForward, only while signed in with a provider that can forward a port.
	PortForward *PortView `json:"portForward,omitempty"`
}

// View returns the current state.
func (m *Manager) View() View {
	// When the folder cannot be read, the selected apps are still shown.
	apps, _ := listApps(m.opts.AppsDir, m.opts.AppName)
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{
		SignedIn: m.cfg.signedIn(), Provider: m.cfg.Provider, Status: m.status,
		Country: m.cfg.Country, City: m.cfg.City,
		KillSwitch: m.cfg.KillSwitch, BlockIPv6: m.cfg.BlockIPv6, IPv6Blocked: m.cfg.ipv6Blocked(), RulesFailed: m.rulesErr != nil,
		Apps: []AppView{}, Speed: [][2]int64{}, Leak: m.leak,
		LastLeak: m.lastLeak, LeakRunning: m.retesting || len(m.leakSlot) > 0,
		Version: m.version, Account: m.cfg.account(), Last: m.last,
	}
	if v.SignedIn {
		v.ProviderName, v.Status.Protocol = m.cfg.providerName(), m.cfg.protocol()
	} else {
		v.Providers = providerChoices(m.providers)
	}
	v.PortForward = m.portViewLocked()
	facts := m.protectionLocked()
	v.Protection = facts.overall()
	if v.RulesFailed && v.Status.Code == "" { // else the flag alone says it
		v.Status.Code = codeRulesFailed
		if v.Status.Error = textRulesFailed; !v.SignedIn {
			v.Status.Error = textRulesRemain
		}
	}
	v.Status.Reconnecting = m.status.State == StateConnecting && m.last != nil
	listed := map[string]bool{}
	for _, a := range apps {
		listed[a.Name] = true
		v.Apps = append(v.Apps, AppView{App: a, Selected: m.cfg.hasApp(a.Name),
			Recovered: slices.Contains(m.cfg.RecoveredUIDs, a.UID)})
	}
	// A selected app that cannot be read is still blocked: show it, so that it
	// can be turned off (it may have been uninstalled).
	for _, name := range m.cfg.Apps {
		if !listed[name] {
			v.Apps = append(v.Apps, AppView{App: missingApp(name, m.cfg.AppUIDs[name]), Selected: true})
		}
	}
	for i := range v.Apps {
		v.Apps[i].Protection = facts.app(v.Apps[i])
	}
	if use := m.portUseShownLocked(); v.PortForward != nil && v.PortForward.State == portActive && use.uid != 0 {
		for _, a := range v.Apps {
			if a.UID == use.uid && (a.Selected || a.Recovered) {
				v.PortForward.App = a.Title
				break
			}
		}
	}
	// Protected apps first, Docker apps (not supported) last.
	rank := func(a AppView) int {
		switch {
		case a.Selected, a.Recovered:
			return 0
		case a.Docker:
			return 2
		}
		return 1
	}
	sort.SliceStable(v.Apps, func(i, j int) bool { return rank(v.Apps[i]) < rank(v.Apps[j]) })
	for _, s := range m.speed.samples {
		v.Speed = append(v.Speed, [2]int64{int64(s.Down), int64(s.Up)})
	}
	if m.status.State == StateConnected {
		v.TotalDown, v.TotalUp = m.speed.rx-m.speed.rx0, m.speed.tx-m.speed.tx0
	}
	return v
}
