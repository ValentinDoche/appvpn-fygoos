package appvpn

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestWithTheTunnelDownTheKillSwitchLosesNoRule(t *testing.T) {
	up, down := testRules(), testRules()
	up.dns, down.dns = netip.MustParseAddr(nordDNS), netip.Addr{}
	if got := down.both(); got != up.both() || strings.Contains(got, "invalid") {
		t.Errorf("tunnel down, got:\n%s", got)
	}
}

// Whatever the options, an app that must be blocked ends on a REJECT, after a
// known list of exceptions.
func TestEachBlockedAppEndsOnARejectAfterTheKnownExceptions(t *testing.T) {
	const app = "-m owner --uid-owner 1001 "
	allowed := map[string][]string{
		"APPVPN_KILL": {app + "-o lo -d 103.86.96.100 -m mark --mark 0x5c0/0xfff -j RETURN", app + "-o lo -j RETURN", app + "-o appvpn0 -j RETURN",
			app + "-d 10.0.0.0/8 -j RETURN", app + "-d 172.16.0.0/12 -j RETURN", app + "-d 192.168.0.0/16 -j RETURN",
			app + "-d 100.64.0.0/10 -j RETURN", app + "-d 169.254.0.0/16 -j RETURN"},
		"APPVPN_KILL6": {app + "-o lo -j RETURN", app + "-d fe80::/10 -j RETURN", app + "-d fc00::/7 -j RETURN", app + "-d 2001:db8:1::/64 -j RETURN"},
	}
	for name, c := range map[string]struct {
		killSwitch, blockIPv6, tunnel bool
		chains                        []string
	}{
		"kill switch":                   {true, false, true, []string{"APPVPN_KILL", "APPVPN_KILL6"}},
		"kill switch, tunnel down":      {true, false, false, []string{"APPVPN_KILL", "APPVPN_KILL6"}},
		"IPv6 block alone":              {false, true, true, []string{"APPVPN_KILL6"}},
		"IPv6 block alone, tunnel down": {false, true, false, []string{"APPVPN_KILL6"}},
	} {
		fr := testRules()
		fr.killSwitch, fr.blockIPv6 = c.killSwitch, c.blockIPv6
		if !c.tunnel {
			fr.dns = netip.Addr{}
		}
		for _, chain := range c.chains {
			var rules, exceptions []string
			for _, r := range fr.chainRules()[chain] {
				if strings.HasPrefix(r, app) {
					rules = append(rules, r)
				}
				if strings.HasPrefix(r, app) && !strings.HasSuffix(r, "-j REJECT") {
					exceptions = append(exceptions, r)
				}
			}
			if len(rules) == 0 || rules[len(rules)-1] != app+"-j REJECT" {
				t.Errorf("%s: %s does not end on a REJECT:\n%s", name, chain, strings.Join(rules, "\n"))
			}
			if !slices.Equal(exceptions, allowed[chain]) {
				t.Errorf("%s: exceptions of %s:\n%s", name, chain, strings.Join(exceptions, "\n"))
			}
		}
	}
}
