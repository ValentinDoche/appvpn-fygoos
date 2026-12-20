//go:build linux

package appvpn

import "sort"

// AppView is an app in the UI.
type AppView struct {
	App
	Selected bool `json:"selected"`
}

// View is everything the UI shows, from GET /api/state.
type View struct {
	SignedIn   bool        `json:"signedIn"`
	Provider   string      `json:"provider"`
	Status     Status      `json:"status"`
	Country    string      `json:"country"`
	City       string      `json:"city"`
	KillSwitch bool        `json:"killSwitch"`
	BlockIPv6  bool        `json:"blockIPv6"`
	Apps       []AppView   `json:"apps"`
	Speed      [][2]int64  `json:"speed"` // [down, up] bytes/s, oldest first
	TotalDown  uint64      `json:"totalDown"`
	TotalUp    uint64      `json:"totalUp"`
	Leak       *LeakResult `json:"leak"`
	CanEdit    bool        `json:"canEdit"`
}

// View returns the current state; canEdit tells the UI whether changes are
// accepted from this client.
func (m *Manager) View(canEdit bool) View {
	apps := listApps(m.opts.AppsDir, m.opts.AppName)
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{
		SignedIn: m.cfg.signedIn(), Provider: m.cfg.Provider, Status: m.status,
		Country: m.cfg.Country, City: m.cfg.City,
		KillSwitch: m.cfg.KillSwitch, BlockIPv6: m.cfg.BlockIPv6,
		Apps: []AppView{}, Speed: [][2]int64{}, Leak: m.leak, CanEdit: canEdit,
	}
	for _, a := range apps {
		v.Apps = append(v.Apps, AppView{App: a, Selected: m.cfg.hasApp(a.Name)})
	}
	// Protected apps first, Docker apps (not supported) last.
	rank := func(a AppView) int {
		switch {
		case a.Selected:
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
