package appvpn

import (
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

// changes prints the "ip" commands that bring the rules shown to want.
func changes(shown string, want []ipRule) string {
	add, del := diffRules(parseRules(shown), want)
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
		shown string
		want  []ipRule
	}{
		"first_start_two_apps":  {otherRules, wantedRules([]int{1002, 1001})},
		"no_apps":               {otherRules, wantedRules(nil)},
		"one_app_replaced":      {otherRules + ourRules, wantedRules([]int{1002})},
		"one_app_added":         {otherRules + ourRules, wantedRules([]int{1001, 1002})},
		"everything_removed":    {otherRules + ourRules, nil},
		"duplicate_rule_erased": {ourRules + ourRules, wantedRules([]int{1001})},
	} {
		t.Run(name, func(t *testing.T) { golden(t, "rules_"+name+".txt", changes(c.shown, c.want)) })
	}
}

func TestNothingChangesWhenTheRulesAreAlreadyThere(t *testing.T) {
	if got := changes(otherRules+ourRules, wantedRules([]int{1001, 1001})); got != "" {
		t.Errorf("unexpected changes:\n%s", got)
	}
}

func TestRulesOfOtherSoftwareAreNeverOurs(t *testing.T) {
	if got := parseRules(otherRules); len(got) != 0 {
		t.Errorf("taken for ours: %+v", got)
	}
}

func TestProtocolNumbersAreRecognisedWithoutEtcProtocols(t *testing.T) {
	numbers := strings.NewReplacer("ipproto udp", "ipproto ipproto-17", "ipproto tcp", "ipproto 6").Replace(ourRules)
	if !slices.Equal(parseRules(numbers), parseRules(ourRules)) {
		t.Errorf("got %+v", parseRules(numbers))
	}
}
