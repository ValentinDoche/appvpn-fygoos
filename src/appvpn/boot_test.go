//go:build linux

package appvpn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// blockFile writes a boot block for these users and returns its path.
func blockFile(t *testing.T, uids ...int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "block.json")
	if err := (bootBlock{Version: bootBlockVersion, UIDs: uids}).save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func expectBlockFile(t *testing.T, when, path string, want ...int) {
	t.Helper()
	b, err := readBootBlock(path)
	if err != nil || !slices.Equal(b.UIDs, want) {
		t.Errorf("%s: the file has %v, err %v, want %v", when, b.UIDs, err, want)
	}
}

func TestTheBootBlocksTheUsersOfTheFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "block.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path    string
		inPlace []int // users of the rules
		fail    error
		want    []string
		failed  bool
	}{
		"nothing before":          {path: blockFile(t, 21001), want: []string{blocked}},
		"App VPN already there":   {path: blockFile(t, 21001), inPlace: []int{21001, 21002}},
		"one user is not blocked": {path: blockFile(t, 21001), inPlace: []int{21002}, want: []string{blocked}},
		"no file":                 {path: bad + ".none"},
		"damaged file":            {path: bad, failed: true},
		"rules that fail":         {path: blockFile(t, 21001), fail: errors.New("locked"), want: []string{blocked, blocked, blocked}, failed: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			net := &fakeNetwork{uids: c.inPlace, fail: c.fail}
			if err := blockAtBoot(net, c.path); (err != nil) != c.failed || c.fail != nil && !errors.Is(err, c.fail) {
				t.Errorf("%s: err = %v", name, err)
			}
			expectCalls(t, name, net.take(), c.want...)
		})
	}
}

// slowNetwork is a kernel whose rules take longer and longer to load.
type slowNetwork struct {
	fakeNetwork
	delay time.Duration
}

func (s *slowNetwork) apply(firewallRules) error {
	time.Sleep(s.delay)
	return nil
}

func TestTheBootOfTheNASDoesNotWaitForeverForTheBlock(t *testing.T) {
	path := blockFile(t, 21001)
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		if err := blockAtBoot(&slowNetwork{delay: time.Hour}, path); !errors.Is(err, errBootTimeout) {
			t.Errorf("err = %v", err)
		}
		if waited := time.Since(begin); waited != bootTimeout {
			t.Errorf("waited %v", waited)
		}
		time.Sleep(time.Hour)
	})
}

func TestTheRealCommandsOfTheBootAddTheTwoLayersAndRemoveNothing(t *testing.T) {
	calls := fakeCommands(t, noRules())
	if err := Boot(blockFile(t, 21001)); err != nil {
		t.Fatal(err)
	}
	got := lines(calls())
	expectOrder(t, got, "iptables-restore", "-I OUTPUT -j APPVPN_KILL", "ip -4 rule add priority 5100 uidrange 21001-21001 lookup 5180")
	expectNoRemoval(t, got)
	if text := strings.Join(got, "\n"); strings.Contains(text, " link ") || strings.Contains(text, "dev appvpn0") {
		t.Errorf("the boot touches the tunnel:\n%s", text)
	}
}

func TestTheBlockIsInPlaceOnlyWithItsUsersAndBothFirewalls(t *testing.T) {
	const rules = `echo "5100:	from all uidrange 21001-21001 lookup 5180"`
	const jumpGone = `case "$*" in *" -C OUTPUT -j APPVPN_KILL"*) exit 1;; esac`
	for name, c := range map[string]struct {
		uid                     int
		ip, iptables, ip6tables string
		want, failed            bool
	}{
		"kill switch off":   {uid: 21001, ip: rules, iptables: `case "$*" in *" -C APPVPN_KILL -m owner --uid-owner 21001 -j REJECT"*) exit 1;; esac`},
		"no chain at all":   {uid: 21001, ip: rules, iptables: `case "$*" in *" -S "*) exit 1;; esac; exit 2`},
		"all there":         {uid: 21001, ip: rules, want: true},
		"another user":      {uid: 21002, ip: rules},
		"no rule":           {uid: 21001},
		"no IPv4 firewall":  {uid: 21001, ip: rules, iptables: jumpGone},
		"no IPv6 firewall":  {uid: 21001, ip: rules, ip6tables: jumpGone, want: !hasIPv6()},
		"rules unreadable":  {uid: 21001, ip: "exit 2", failed: true},
		"iptables is stuck": {uid: 21001, ip: rules, iptables: "exit 4", failed: true},
	} {
		fakeCommands(t, map[string]string{"ip": c.ip, "iptables": c.iptables, "ip6tables": c.ip6tables})
		if got, err := blockInPlace([]int{c.uid}); got != c.want || (err != nil) != c.failed {
			t.Errorf("%s: %v, err %v", name, got, err)
		}
	}
}

func TestEachTableMovesItsJumpsInOneTransaction(t *testing.T) {
	stdin := filepath.Join(t.TempDir(), "stdin")
	calls := fakeCommands(t, map[string]string{
		"iptables": `case "$*" in
*"filter -S OUTPUT") echo "-P OUTPUT ACCEPT"; echo "-A OUTPUT -j DOCKER"; echo "-A OUTPUT -j APPVPN_KILL";;
*"filter -S FORWARD") echo "-A FORWARD -j DOCKER-USER"; echo "-A FORWARD -j APPVPN_FWD";;
*"nat -S OUTPUT") echo "-A OUTPUT -j APPVPN_DNS"; echo "-A OUTPUT -j DOCKER";;
esac`,
		"ip6tables":        "",
		"iptables-restore": `while read -r l; do echo "$l"; done >> '` + stdin + `'`,
	})
	if err := raiseJumps(); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(calls(), "iptables-restore -w 5 --noflush"); n != 1 {
		t.Errorf("%d transactions, want the filter table alone:\n%s", n, calls())
	}
	data, err := os.ReadFile(stdin)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(data)), "\n")
	slices.Sort(got[1 : len(got)-1]) // the parents come in any order
	want := []string{"*filter", "-D FORWARD -j APPVPN_FWD", "-D OUTPUT -j APPVPN_KILL", "-I FORWARD -j APPVPN_FWD", "-I OUTPUT -j APPVPN_KILL", "COMMIT"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheBootBlockFollowsEveryChangeOfTheSettings(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	path := filepath.Join(t.TempDir(), "block.json")
	m.opts.BootBlock = path
	m.Start(context.Background())
	expectBlockFile(t, "start", path, 21001)

	on, off := true, false
	do := func(when string, err error, want ...int) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", when, err)
		}
		expectBlockFile(t, when, path, want...)
	}
	do("kill switch off", m.SetOptions(&off, nil))
	do("kill switch on", m.SetOptions(&on, nil), 21001)
	do("sign-out", m.SignOut())
	do("sign-in", m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}), 21001)
	do("app off", m.SetApp("mine", false))
	m.Stop()

	cfg := oneApp()
	cfg.KillSwitch = false
	if err := cfg.save(m.opts.StateDir); err != nil {
		t.Fatal(err)
	}
	stale := blockFile(t, 21001)
	m, err := New(Options{StateDir: m.opts.StateDir, AppsDir: t.TempDir(), BootBlock: stale})
	if err != nil {
		t.Fatal(err)
	}
	m.net = net
	locked(m, func() { m.providers = nil })
	m.Start(context.Background())
	m.Stop()
	expectBlockFile(t, "start with the kill switch off and an old file", stale)
}

func TestABootBlockThatCannotBeSavedIsTriedAgainAndDoesNotUndoTheChange(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	dir := filepath.Join(t.TempDir(), "later")
	m.opts.BootBlock = filepath.Join(dir, "block.json")
	on := true
	if err := m.SetOptions(&on, nil); err != nil {
		t.Errorf("the change is refused: %v", err)
	}
	if got := m.boot.text(m.opts.BootBlock); !strings.HasPrefix(got, "no file, not up to date;") {
		t.Errorf("diagnostics: %q", got)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m.tick(time.Now(), false)
	expectBlockFile(t, "next sample", m.opts.BootBlock, 21001)
	if got := m.boot.text(m.opts.BootBlock); !strings.HasPrefix(got, "file present;") {
		t.Errorf("diagnostics: %q", got)
	}
}

func TestTheBootBlockFollowsAnAppWhoseNewUserCannotBeSavedInTheSettings(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.opts.BootBlock = blockFile(t, 21009) // the user before
	locked(m, func() { m.cfg.AppUIDs = map[string]int{"mine": 21001, "removed": 21009} })
	m.opts.StateDir = filepath.Join(t.TempDir(), "missing")
	locked(m, func() { m.resolveAppsLocked() })
	expectBlockFile(t, "settings that can't be saved", m.opts.BootBlock, 21001)
}

func TestSettingsThatAreGoneAreNotTakenForAUserWhoNeverSignedIn(t *testing.T) {
	damaged := blockFile(t, 21001)
	if err := os.WriteFile(damaged, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	signedOut := oneApp().withoutCredentials()
	for name, c := range map[string]struct {
		saved *Config
		block string
		lost  bool
	}{
		"settings gone":                   {nil, blockFile(t, 21001), true},
		"gone, the block is damaged":      {nil, damaged, true},
		"first install":                   {nil, filepath.Join(t.TempDir(), "block.json"), false},
		"no boot block":                   {nil, "", false},
		"signed out, an old block stayed": {&signedOut, blockFile(t, 21001), false},
	} {
		dir := t.TempDir()
		if c.saved != nil {
			if err := c.saved.save(dir); err != nil {
				t.Fatal(err)
			}
		}
		m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn", BootBlock: c.block})
		if m.lost != c.lost || errors.Is(err, ErrConfigUnreadable) != c.lost {
			t.Errorf("%s: lost %v, err %v", name, m.lost, err)
		}
		net := withFakes(t, m)
		net.uids = []int{21001}
		m.Start(context.Background())
		m.Stop()
		if removed := slices.Contains(net.take(), "remove rules"); removed == c.lost {
			t.Errorf("%s: rules removed %v", name, removed)
		}
		if _, err := os.Stat(c.block); (err == nil) != c.lost {
			t.Errorf("%s: block file: %v", name, err)
		}
	}
}

func TestASignOutThenARestartIsNotTakenForLostSettings(t *testing.T) {
	m, _ := fakeManager(t, oneApp())
	m.opts.BootBlock = blockFile(t, 21001)
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	if m, err := New(m.opts); err != nil || m.lost {
		t.Errorf("lost %v, err %v", m.lost, err)
	}
}

func TestTheUsersOfTheRulesAndOfTheBootBlockStayBlockedWhenTheSettingsAreLost(t *testing.T) {
	m, net := lostManager(t, 21002)
	m.Start(context.Background())
	m.Stop()
	expectCalls(t, "start", net.take(), "apply [21001 21002] kill switch true tunnel false", "jumps first", "tunnel down")

	// Not known: nothing is applied, which would remove the rules of the others.
	m, net = lostManager(t, 21002)
	net.uidsErr = errors.New("locked")
	m.Start(context.Background())
	m.Stop()
	expectCalls(t, "start, rules unreadable", net.take(), "jumps first", "tunnel down")
	net.uidsErr = nil
	m.tick(time.Now(), false)
	expectCalls(t, "next sample", net.take(), "apply [21001 21002] kill switch true tunnel false")
}

func TestTheTemporaryFilesOfTheBootBlockAreRemovedAtTheStart(t *testing.T) {
	path := blockFile(t, 21001)
	dir := filepath.Dir(path)
	for _, name := range []string{"block.json.12345", "appvpn"} {
		writeState(t, dir, name, "")
	}
	if _, err := New(Options{StateDir: t.TempDir(), AppsDir: t.TempDir(), BootBlock: path}); !errors.Is(err, ErrConfigUnreadable) {
		t.Fatal(err)
	}
	var left []string
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if err != nil || !slices.Equal(left, []string{"appvpn", "block.json"}) {
		t.Errorf("left %v, err %v", left, err)
	}
}

func TestACleanupRemovesTheBootBlockToo(t *testing.T) {
	fakeCommands(t, map[string]string{"ip": "", "iptables": "exit 1", "ip6tables": "exit 1"})
	path := blockFile(t, 21001)
	if err := Cleanup(""); err != nil {
		t.Fatal(err)
	}
	expectBlockFile(t, "without the file", path, 21001)
	if err := Cleanup(path); err != nil {
		t.Fatal(err)
	}
	expectBlockFile(t, "with the file", path)
}

func TestOurJumpsAreRaisedAgainUntilItWorks(t *testing.T) {
	m, net := fakeManager(t, oneApp())
	net.fail = errors.New("locked")
	locked(m, func() { m.raiseJumpsLocked() })
	net.fail = nil
	net.take()
	m.tick(time.Now(), false)
	if calls := net.take(); !slices.Contains(calls, "jumps first") {
		t.Errorf("not tried again: %q", calls)
	}
	m.tick(time.Now(), false)
	if calls := net.take(); slices.Contains(calls, "jumps first") {
		t.Errorf("raised at every sample: %q", calls)
	}
}

// lostManager has lost its settings; the boot block has app 21001.
func lostManager(t *testing.T, inPlace ...int) (*Manager, *fakeNetwork) {
	t.Helper()
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn", BootBlock: blockFile(t, 21001)})
	if !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("err = %v", err)
	}
	net := withFakes(t, m)
	net.uids = inPlace
	return m, net
}

func TestWithoutItsSettingsAppVPNKeepsTheBlockOfTheBoot(t *testing.T) {
	m, net := lostManager(t, 21001)
	m.Start(context.Background())
	m.mu.Lock()
	m.applyRulesLocked()
	m.mu.Unlock()
	expectCalls(t, "start, block in place", net.take(), "jumps first")
	m.Stop()
	expectCalls(t, "stop", net.take(), "tunnel down")
	expectBlockFile(t, "after the stop", m.opts.BootBlock, 21001)

	m, net = lostManager(t) // the boot could not block, or the rules were removed since
	net.fail = errors.New("locked")
	m.Start(context.Background())
	m.Stop()
	expectCalls(t, "start, block missing", net.take(), blocked, "jumps first", "tunnel down")
	net.fail = nil
	m.tick(time.Now(), false)
	expectCalls(t, "next sample", net.take(), "jumps first", blocked)
	m.tick(time.Now(), true)
	expectCalls(t, "then", net.take())
	expectBlockFile(t, "at the end", m.opts.BootBlock, 21001)
}

func TestASignInAfterTheSettingsAreLostKeepsTheUsersOfTheBootBlock(t *testing.T) {
	for name, inPlace := range map[string][]int{"rules of the boot in place": {21001}, "rules gone": nil} {
		m, net := lostManager(t, inPlace...)
		if err := m.SignIn(context.Background(), ProviderNordVPN, Credentials{Token: "test"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if calls := net.take(); len(calls) == 0 || calls[0] != blocked {
			t.Errorf("%s: calls %q, want %q first", name, calls, blocked)
		}
		expectBlockFile(t, name+", sign-in", m.opts.BootBlock, 21001)
		if cfg, err := loadConfig(m.opts.StateDir); err != nil || !slices.Equal(cfg.uidList(), []int{21001}) {
			t.Errorf("%s: saved users %v, err %v", name, cfg.uidList(), err)
		}
		if err := m.SignOut(); err != nil {
			t.Fatal(err)
		}
		expectBlockFile(t, name+", sign-out", m.opts.BootBlock)
	}
}

func TestTheDiagnosticsTellWhetherTheBlockOfTheBootWasFound(t *testing.T) {
	state := func(path string, inPlace ...int) string {
		m, net := fakeManager(t, oneApp())
		net.uids, m.opts.BootBlock = inPlace, path
		m.Start(context.Background())
		m.Stop()
		for line := range strings.Lines(m.Diagnostics(func(string, string, ...string) (string, error) { return "", nil })) {
			if text, ok := strings.CutPrefix(line, "Block at boot: "); ok {
				return strings.TrimSpace(text)
			}
		}
		return "no line"
	}
	damaged := blockFile(t, 21001)
	if err := os.WriteFile(damaged, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ got, want string }{
		{state(""), "off"},
		{state(filepath.Join(t.TempDir(), "block.json")), "file present; when App VPN started: not expected"},
		{state(blockFile(t, 21001), 21001), "file present; when App VPN started: in place"},
		{state(blockFile(t, 21001)), "file present; when App VPN started: NOT in place"},
		{state(damaged), "file present; when App VPN started: not known"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
