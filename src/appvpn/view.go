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
}

// View is everything the UI shows, from GET /api/state.
type View struct {
	SignedIn   bool   `json:"signedIn"`
	Provider   string `json:"provider"`
	Status     Status `json:"status"`
	Country    string `json:"country"`
	City       string `json:"city"`
	KillSwitch bool   `json:"killSwitch"`
	BlockIPv6  bool   `json:"blockIPv6"`
	// IPv6Blocked: in effect, by the option or by the kill switch.
	IPv6Blocked bool        `json:"ipv6Blocked"`
	Apps        []AppView   `json:"apps"`
	Speed       [][2]int64  `json:"speed"` // [down, up] bytes/s, oldest first
	TotalDown   uint64      `json:"totalDown"`
	TotalUp     uint64      `json:"totalUp"`
	Leak        *LeakResult `json:"leak"`
	CanEdit     bool        `json:"canEdit"`
	// RulesFailed: the network rules could not be applied (the protection may be
	// incomplete) or, signed out, removed (apps may stay blocked).
	RulesFailed bool `json:"rulesFailed"`
}

// View returns the current state; canEdit tells the UI whether changes are
// accepted from this client.
func (m *Manager) View(canEdit bool) View {
	// When the folder cannot be read, the selected apps are still shown.
	apps, _ := listApps(m.opts.AppsDir, m.opts.AppName)
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{
		SignedIn: m.cfg.signedIn(), Provider: m.cfg.Provider, Status: m.status,
		Country: m.cfg.Country, City: m.cfg.City,
		KillSwitch: m.cfg.KillSwitch, BlockIPv6: m.cfg.BlockIPv6, IPv6Blocked: m.cfg.ipv6Blocked(), RulesFailed: m.rulesErr != nil,
		Apps: []AppView{}, Speed: [][2]int64{}, Leak: m.leak, CanEdit: canEdit,
	}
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
