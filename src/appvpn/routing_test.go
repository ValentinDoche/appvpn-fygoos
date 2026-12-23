package appvpn

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// otherRules: "ip rule show" on a NAS with Tailscale and other software that
// uses our priorities or tables.
const otherRules = `0:	from all lookup local
5099:	from all fwmark 0x1/0xff lookup 100
5099:	from 192.168.1.5 lookup 5181
5099:	from all fwmark 0x5c0/0xfff iif eth0 lookup 5181
5098:	from 10.5.0.2 lookup 200
5098:	from 10.5.0.2 fwmark 0x1/0xff lookup 5181
5100:	from all uidrange 1001-1001 lookup 200
5100:	not from all uidrange 1001-1001 lookup 5180
5100:	from all uidrange 1001-1001 unreachable
5210:	from all fwmark 0x80000/0xff0000 lookup main
5270:	from all lookup 52
32766:	from all lookup main
32767:	from all lookup default
`

// ourRules: what "ip rule show" prints for uid 1001.
const ourRules = `5099:	from all fwmark 0x5c0/0xfff lookup 5181
5099:	from all fwmark 0x5c2/0xfff lookup 5181
5099:	from all uidrange 1001-1001 ipproto udp dport 53 lookup 5181
5099:	from all uidrange 1001-1001 ipproto tcp dport 53 lookup 5181
5100:	from all uidrange 1001-1001 lookup 5180
`

// sourceRule: what is added while the tunnel has its address.
const sourceRule = "5098:	from 10.5.0.2 lookup 5181\n"

// ourRules6: the same for "ip -6 rule show".
const ourRules6 = "5100:	from all uidrange 1001-1001 lookup 5182\n"

// changes prints the "ip" commands that bring the rules shown to want.
func changes(family, shown string, want []ipRule) string {
	add, del := diffRules(parseRules(family, shown), want)
	var b strings.Builder
	for _, r := range add {
		b.WriteString("ip " + strings.Join(r.args("add"), " ") + "\n")
	}
	for _, r := range del {
		b.WriteString("ip " + strings.Join(r.args("del"), " ") + "\n")
	}
	return b.String()
}

func TestRuleChangesMatchTheGoldenFile(t *testing.T) {
	for name, c := range map[string]struct {
		family string
		shown  string
		want   []ipRule
	}{
		"first_start_two_apps":      {ipv4, otherRules, wantedRules(firewallRules{uids: []int{1002, 1001}})},
		"no_apps":                   {ipv4, otherRules, wantedRules(firewallRules{})},
		"one_app_replaced":          {ipv4, otherRules + ourRules, wantedRules(firewallRules{uids: []int{1002}})},
		"one_app_added":             {ipv4, otherRules + ourRules, wantedRules(firewallRules{uids: []int{1001, 1002}})},
		"tunnel_address_replaced":   {ipv4, otherRules + ourRules + sourceRule, wantedRules(firewallRules{uids: []int{1001}, source: netip.MustParseAddr("10.2.0.2")})},
		"everything_removed":        {ipv4, otherRules + ourRules + sourceRule, nil},
		"duplicate_rule_erased":     {ipv4, ourRules + ourRules, wantedRules(firewallRules{uids: []int{1001}})},
		"ipv6_first_start_two_apps": {ipv6, otherRules, wantedRules6([]int{1002, 1001})},
		"ipv6_one_app_replaced":     {ipv6, otherRules + ourRules6, wantedRules6([]int{1002})},
		"ipv6_everything_removed":   {ipv6, otherRules + ourRules6, nil},
	} {
		t.Run(name, func(t *testing.T) { golden(t, "rules_"+name+".txt", changes(c.family, c.shown, c.want)) })
	}
}

func TestNothingChangesWhenTheRulesAreAlreadyThere(t *testing.T) {
	got := changes(ipv4, otherRules+ourRules, wantedRules(firewallRules{uids: []int{1001, 1001}})) +
		changes(ipv6, otherRules+ourRules6, wantedRules6([]int{1001, 1001}))
	if got != "" {
		t.Errorf("unexpected changes:\n%s", got)
	}
}

func TestOnlyTheLocalIPv6PrefixesThatAreGoneAreForgotten(t *testing.T) {
	const shown = `throw 2001:db8:1::/64 dev lo metric 1024 error -11 pref medium
throw 2001:db8:2::/64 dev lo metric 1024 error -11 pref medium
throw fe80::/10 dev lo metric 1024 error -11 pref medium
throw fc00::/7 dev lo metric 1024 error -11 pref medium
unreachable default dev lo metric 4278198272 error -113 pref medium
`
	got := staleThrows(shown, slices.Concat(localNetworks6, []string{"2001:db8:2::/64"}))
	if !slices.Equal(got, []string{"2001:db8:1::/64"}) {
		t.Errorf("stale = %v", got)
	}
}

func TestRulesOfOtherSoftwareAreNeverOurs(t *testing.T) {
	for _, family := range []string{ipv4, ipv6} {
		if got := parseRules(family, otherRules); len(got) != 0 {
			t.Errorf("%s: taken for ours: %+v", family, got)
		}
	}
}

func TestProtocolNumbersAreRecognisedWithoutEtcProtocols(t *testing.T) {
	numbers := strings.NewReplacer("ipproto udp", "ipproto ipproto-17", "ipproto tcp", "ipproto 6").Replace(ourRules)
	if got := parseRules(ipv4, numbers); !slices.Equal(got, parseRules(ipv4, ourRules)) {
		t.Errorf("got %+v", got)
	}
}

func TestTheProtectedUsersAreReadBackFromTheRules(t *testing.T) {
	shown := otherRules + ourRules + "5100:	from all uidrange 1003-1003 lookup 5180\n" +
		"5100:	from all uidrange 2000-2999 lookup 5180\n"
	if got := ruleUIDs(shown); !slices.Equal(got, []int{1001, 1003}) {
		t.Errorf("users = %v, want 1001 and 1003", got)
	}
	if got := ruleUIDs(otherRules); len(got) != 0 {
		t.Errorf("other software's users taken for ours: %v", got)
	}
}
