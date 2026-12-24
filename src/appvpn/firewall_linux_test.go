package appvpn

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeCommands replaces every command by a shell script, by name, and returns
// the log of the calls. Nothing else is in PATH: the real iptables can't run.
func fakeCommands(t *testing.T, scripts map[string]string) func() string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	for name, script := range scripts {
		body := "#!/bin/sh\necho \"" + name + " $*\" >> '" + log + "'\n" + script + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return func() string {
		data, _ := os.ReadFile(log)
		return string(data)
	}
}

func TestTheKillSwitchIsConnectedEvenWhenALaterTableFails(t *testing.T) {
	calls := fakeCommands(t, map[string]string{
		"iptables-restore": "echo 'mangle: failed' >&2; exit 1",
		// Only the filter table was committed: the other chains don't exist.
		"iptables": `case "$*" in *"-t filter -C"*) exit 1;; *"-t filter -I"*) exit 0;; esac; exit 2`,
	})
	err := loadRules(chainsOf("iptables"), testRules())
	if err == nil || !strings.Contains(err.Error(), "mangle: failed") {
		t.Errorf("err = %v, want the failure of the load", err)
	}
	for _, c := range chains[:4] {
		if want := "-t filter -I " + c.parent + " -j " + c.name; !strings.Contains(calls(), want) {
			t.Errorf("no jump added with %q", want)
		}
	}
}

func TestAChainThatCannotBeRemovedIsAnError(t *testing.T) {
	fakeCommands(t, map[string]string{
		"iptables":  `case "$*" in *"-S APPVPN_KILL") exit 0;; esac; exit 1`,
		"ip6tables": "exit 1",
	})
	err := removeFirewall()
	if err == nil || !strings.Contains(err.Error(), "APPVPN_KILL is still there") {
		t.Errorf("err = %v", err)
	}
}

func TestALockedFirewallIsNotTakenForARemovedOne(t *testing.T) {
	fakeCommands(t, map[string]string{"iptables": "exit 4", "ip6tables": "exit 4"})
	if removeFirewall() == nil {
		t.Error("no error though iptables could not answer")
	}
}

func TestThereIsNothingToRemoveWithoutOurChains(t *testing.T) {
	calls := fakeCommands(t, map[string]string{"iptables": "exit 1", "ip6tables": "exit 1"})
	if err := removeFirewall(); err != nil {
		t.Error(err)
	}
	if strings.Contains(calls(), " -D ") {
		t.Errorf("useless commands:\n%s", calls())
	}
}

func TestAnOldRuleStaysWhenItsReplacementCannotBeAdded(t *testing.T) {
	calls := fakeCommands(t, map[string]string{
		"ip": `case "$*" in *"rule show") echo "5100: from all uidrange 1001-1001 lookup 5182";; *"rule add"*) exit 2;; esac`,
	})
	if applyRouting6(firewallRules{uids: []int{1001}, killSwitch: true}) == nil {
		t.Error("no error though nothing could be added")
	}
	if got := calls(); strings.Contains(got, " del ") || strings.Contains(got, "flush") {
		t.Errorf("the old barrier was removed:\n%s", got)
	}
}

// expectOrder wants the first call to come before every call of the second kind.
func expectOrder(t *testing.T, calls, first, then string) {
	t.Helper()
	i, j := strings.Index(calls, first), strings.Index(calls, then)
	if i < 0 || j < 0 || i > j {
		t.Errorf("want %q before %q:\n%s", first, then, calls)
	}
}

func TestTheAddressOfTheTunnelIsGuardedAsLongAsTheInterfaceHasIt(t *testing.T) {
	scripts := map[string]string{"ip": "", "iptables": "", "iptables-restore": "", "ip6tables": "exit 1"}
	calls := fakeCommands(t, scripts)
	if err := configureLink(TunnelConfig{Address: netip.MustParsePrefix("10.5.0.2/32")}); err != nil {
		t.Fatal(err)
	}
	expectOrder(t, calls(), "ip -4 rule add priority 5098 from 10.5.0.2 lookup 5181", "ip addr replace")
	expectOrder(t, calls(), "iptables-restore", "ip addr replace")

	scripts["iptables"] = "exit 1" // no chain
	calls = fakeCommands(t, scripts)
	if err := removeRules(); err != nil {
		t.Fatal(err)
	}
	expectOrder(t, calls(), "ip link del appvpn0", "iptables")
	expectOrder(t, calls(), "ip link del appvpn0", "ip -4 rule")
}
