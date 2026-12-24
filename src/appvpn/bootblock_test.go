package appvpn

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestTheBootBlockHoldsWhoAStopLeavesBlocked(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Config)
		want   []int
	}{
		"kill switch on":               {func(*Config) {}, []int{21001}},
		"IPv6 block off":               {func(c *Config) { c.BlockIPv6 = false }, []int{21001}},
		"recovered users too, once":    {func(c *Config) { c.RecoveredUIDs = []int{21003, 21001, 21002} }, []int{21001, 21002, 21003}},
		"kill switch off":              {func(c *Config) { c.KillSwitch = false }, nil},
		"signed out":                   {func(c *Config) { *c = c.withoutCredentials() }, nil},
		"no app":                       {func(c *Config) { c.Apps = nil }, nil},
		"an app whose user is unknown": {func(c *Config) { c.AppUIDs = nil }, nil},
	} {
		cfg := oneAppSettings()
		c.change(&cfg)
		if got := cfg.bootBlock().UIDs; !slices.Equal(got, c.want) {
			t.Errorf("%s: users %v, want %v", name, got, c.want)
		}
	}
}

func oneAppSettings() Config {
	cfg := defaultConfig()
	cfg.Provider, cfg.Token = ProviderNordVPN, "canary"
	cfg.Apps, cfg.AppUIDs = []string{"mine"}, map[string]int{"mine": 21001}
	cfg.PortForward, cfg.PortPayload = true, "canary"
	return cfg
}

func TestTheBootBlockFileHoldsTheUsersAndNothingElse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "block.json")
	b := oneAppSettings().bootBlock()
	if err := b.save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if want := `{"version":1,"uids":[21001]}`; err != nil || string(data) != want {
		t.Errorf("file %s, err %v, want %s", data, err, want)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && first.Mode() != 0o600 {
		t.Errorf("mode %v", first.Mode())
	}
	if got, err := readBootBlock(path); err != nil || !slices.Equal(got.UIDs, b.UIDs) {
		t.Errorf("read %v, err %v", got, err)
	}

	if err := b.save(path); err != nil {
		t.Fatal(err)
	}
	if again, err := os.Stat(path); err != nil || !os.SameFile(first, again) {
		t.Errorf("the same content is written again, err %v", err)
	}
	for range 2 { // the second time there is no file
		if err := (bootBlock{}).save(path); err != nil {
			t.Fatal(err)
		}
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 0 {
		t.Errorf("files left: %v, err %v", left, err)
	}
	if got, err := readBootBlock(path); err != nil || len(got.UIDs) != 0 {
		t.Errorf("without a file: %v, err %v", got, err)
	}
}

func TestADamagedBootBlockIsAnErrorAndIsReplaced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "block.json")
	for _, text := range []string{"", "{", `{"version":1}`, `{"version":1,"uids":[]}`, `{"uids":[21001]}`, `{"version":2,"uids":[21001]}`,
		`{"version":1,"uids":[0]}`, `{"version":1,"uids":[-1]}`, `{"version":1,"uids":[4294967295]}`, `{"version":1,"uids":["21001 -j ACCEPT"]}`} {
		writeState(t, dir, "block.json", text)
		if b, err := readBootBlock(path); err == nil || len(b.UIDs) != 0 {
			t.Errorf("%q: read as %v, err %v", text, b, err)
		}
		if err := oneAppSettings().bootBlock().save(path); err != nil {
			t.Fatal(err)
		}
		if b, err := readBootBlock(path); err != nil || len(b.UIDs) != 1 {
			t.Errorf("%q is not replaced: %v, err %v", text, b, err)
		}
	}
}

func TestOurJumpsGoBackAboveTheRulesOfOtherPrograms(t *testing.T) {
	const kill, only = "-A OUTPUT -j APPVPN_KILL", "-A OUTPUT -j APPVPN_ONLY"
	const other, similar = "-A OUTPUT -p udp -j ACCEPT", "-A OUTPUT -p tcp -j APPVPN_KILL"
	const moved = "-D OUTPUT -j APPVPN_ONLY\n-D OUTPUT -j APPVPN_KILL\n-I OUTPUT -j APPVPN_KILL\n-I OUTPUT -j APPVPN_ONLY\n"
	for name, c := range map[string]struct {
		listing []string
		want    string
	}{
		"first already":          {[]string{only, kill, other}, ""},
		"alone":                  {[]string{only, kill}, ""},
		"none of ours":           {[]string{other}, ""},
		"both below":             {[]string{other, only, kill}, moved},
		"one below":              {[]string{only, other, kill}, moved},
		"below a rule like ours": {[]string{similar, only, kill}, moved},
		"twice": {[]string{kill, other, kill},
			"-D OUTPUT -j APPVPN_KILL\n-D OUTPUT -j APPVPN_KILL\n-I OUTPUT -j APPVPN_KILL\n"},
	} {
		listing := strings.Join(append([]string{"-P OUTPUT ACCEPT"}, c.listing...), "\n") + "\n"
		if got := jumpMoves("OUTPUT", jumpsOf("iptables", "filter")["OUTPUT"], listing); got != c.want {
			t.Errorf("%s: got\n%swant\n%s", name, got, c.want)
		}
	}
}
