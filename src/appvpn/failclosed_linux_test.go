package appvpn

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// noRules answers as a machine without any of our rules, and accepts changes.
func noRules() map[string]string {
	check := `case "$*" in *" -C "*|*" -S "*) exit 1;; esac`
	return map[string]string{"ip": "", "iptables": check, "ip6tables": check, "iptables-restore": "", "ip6tables-restore": ""}
}

// expectOrder checks that the first calls with each text come in this order.
func expectOrder(t *testing.T, calls []string, texts ...string) {
	t.Helper()
	last := -1
	for _, text := range texts {
		i := slices.IndexFunc(calls, func(c string) bool { return strings.Contains(c, text) })
		if i <= last {
			t.Errorf("%q is call %d, want it after %d:\n%s", text, i, last, strings.Join(calls, "\n"))
		}
		last = i
	}
}

// oldRoutes6 removes the routes of a version up to 0.4.0-2. Nothing leads to
// them once the rules, which refuse by themselves, are in place.
const oldRoutes6 = "ip -6 route flush table 5182"

func expectNoRemoval(t *testing.T, calls []string) {
	t.Helper()
	for _, c := range calls {
		if slices.Contains(removeTunnel, c) || c == oldRoutes6 {
			continue
		}
		for _, bad := range []string{" -D ", " -F ", " -X ", " del ", " flush "} {
			if strings.Contains(c, bad) {
				t.Errorf("removes a rule: %s", c)
			}
		}
	}
}

func TestTheFirewallBlocksBeforeAnyRouteChangesAndEachTableIsCompleteBeforeItsRules(t *testing.T) {
	calls := fakeCommands(t, noRules())
	if err := applyRules(firewallRules{uids: []int{1001}, killSwitch: true}); err != nil {
		t.Fatal(err)
	}
	got := lines(calls())
	expectOrder(t, got, "iptables-restore", "-I OUTPUT -j APPVPN_KILL", "ip route replace",
		"unreachable default metric 4278198272 table 5180", "unreachable default metric 4278198272 table 5181", "ip -4 rule add")
	if hasIPv6() {
		expectOrder(t, got, "ip6tables-restore", "ip route replace", "ip -6 rule add priority 5102 lookup 5182 nop",
			"goto 5102", "ip -6 rule add priority 5101 uidrange 1001-1001 lookup 5182 unreachable", oldRoutes6)
	}
	expectNoRemoval(t, got)
}

func TestAFirewallThatFailsRemovesNothingAndTheRoutesStillBlock(t *testing.T) {
	scripts := noRules()
	for _, name := range []string{"iptables", "ip6tables", "iptables-restore", "ip6tables-restore"} {
		scripts[name] = "echo locked >&2; exit 4"
	}
	calls := fakeCommands(t, scripts)
	if err := applyRules(firewallRules{uids: []int{1001}, killSwitch: true}); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("err = %v", err)
	}
	got := lines(calls())
	expectOrder(t, got, "unreachable default metric 4278198272 table 5180", "ip -4 rule add priority 5100 uidrange 1001-1001 lookup 5180")
	expectNoRemoval(t, got)
}

func TestANewUserIsBlockedBeforeTheOldOneIsForgotten(t *testing.T) {
	calls := fakeCommands(t, map[string]string{"ip": `[ "$*" = "-4 rule show" ] && echo "5100:	from all uidrange 1001-1001 lookup 5180"; exit 0`})
	if err := updateRules(ipv4, wantedRules(firewallRules{uids: []int{1002}}), nil); err != nil {
		t.Fatal(err)
	}
	expectOrder(t, lines(calls()), "rule add priority 5100 uidrange 1002-1002", "rule del priority 5100 uidrange 1001-1001")
}

func TestNoRuleIsChangedWhenTheOnesInPlaceCannotBeRead(t *testing.T) {
	calls := fakeCommands(t, map[string]string{"ip": "exit 1"})
	if updateRules(ipv4, nil, nil) == nil {
		t.Error("no error")
	}
	expectCalls(t, "update", lines(calls()), "ip -4 rule show")
}

func TestDownBlocksTheAppsOfAKilledServerBeforeItsTunnelGoes(t *testing.T) {
	dir := t.TempDir()
	if err := oneApp().save(dir); err != nil {
		t.Fatal(err)
	}
	scripts := noRules()
	calls := fakeCommands(t, scripts)
	if err := Down(dir); err != nil {
		t.Fatal(err)
	}
	got := lines(calls())
	expectOrder(t, got, "iptables-restore", "ip -4 rule add priority 5100 uidrange 21001-21001 lookup 5180", removeTunnel[0], removeTunnel[2])
	expectNoRemoval(t, got)

	scripts["iptables-restore"] = "echo locked >&2; exit 4"
	calls = fakeCommands(t, scripts)
	if err := Down(dir); err == nil || !strings.Contains(err.Error(), "may not be blocked") {
		t.Errorf("rules that failed: err = %v", err)
	}
	expectNoRemoval(t, lines(calls()))
}

func TestDownWithUnreadableSettingsRemovesTheTunnelOnly(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	calls := fakeCommands(t, noRules())
	if err := Down(dir); !errors.Is(err, ErrConfigUnreadable) {
		t.Errorf("err = %v", err)
	}
	expectCalls(t, "down", lines(calls()), removeTunnel...)
}

func TestAStartReplacesTheRulesThenRemovesTheOldTunnelThenConnects(t *testing.T) {
	signedOut := oneApp()
	signedOut.Provider, signedOut.Token = "", ""
	connects := []string{"ask provider", "tunnel up one", "route", inPlace}
	for name, c := range map[string]struct {
		cfg  Config
		fail error
		want []string
	}{
		"signed in":            {oneApp(), nil, append([]string{blocked, "jumps first", "tunnel down"}, connects...)},
		"rules that fail once": {oneApp(), errors.New("locked"), append([]string{blocked, "jumps first", "tunnel down", blocked}, connects...)},
		"signed out":           {signedOut, nil, []string{"remove rules", "tunnel down"}},
	} {
		synctest.Test(t, func(t *testing.T) {
			m, net := fakeManager(t, c.cfg)
			net.fail = c.fail
			m.Start(context.Background())
			synctest.Wait()
			expectCalls(t, name+", start", net.take(), c.want...)
			m.Stop()
			if c.cfg.signedIn() {
				// Without the DNS of the tunnel, that is about to go.
				expectCalls(t, name+", stop", net.take(), blocked, "tunnel down")
			}
		})
	}
}
