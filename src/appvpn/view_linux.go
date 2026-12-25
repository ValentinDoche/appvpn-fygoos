package appvpn

import (
	"slices"
	"sort"
)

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
