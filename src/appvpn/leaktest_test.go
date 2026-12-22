//go:build linux

package appvpn

import "testing"

func TestTheLeakVerdictNeedsTheHomeAddress(t *testing.T) {
	const home, vpn = "192.0.2.1", "198.51.100.1"
	for _, c := range []struct {
		name                     string
		ip, home                 string
		ipv6, blocked, connected bool
		noLeak, inconclusive     bool
	}{
		{"VPN address", vpn, home, false, true, true, true, false},
		{"home address", home, home, false, true, true, false, false},
		{"home address unknown", vpn, "", false, true, true, false, true},
		{"home address unknown, IPv6 open", vpn, "", true, true, true, false, false},
		{"IPv6 open though blocked", vpn, home, true, true, true, false, false},
		{"IPv6 open, not blocked", vpn, home, true, false, true, true, false},
		{"no address while connected", "", home, false, true, true, false, true},
		{"cut off by the kill switch", "", home, false, true, false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := LeakResult{IP: c.ip, IPv6: c.ipv6}
			r.judge(c.home, c.blocked, c.connected)
			if r.NoLeak != c.noLeak || r.Inconclusive != c.inconclusive {
				t.Errorf("noLeak %v, inconclusive %v", r.NoLeak, r.Inconclusive)
			}
		})
	}
}

func TestTheKillSwitchCountsAsAnIPv6Block(t *testing.T) {
	cfg := oneApp()
	cfg.BlockIPv6 = false
	m, _ := fakeManager(t, cfg)
	if v := m.View(true); !v.IPv6Blocked || v.BlockIPv6 {
		t.Errorf("in effect %v, option %v", v.IPv6Blocked, v.BlockIPv6)
	}
}
