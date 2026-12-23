package appvpn

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigDefaultsBlockLeaks(t *testing.T) {
	c, err := loadConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !c.KillSwitch || !c.BlockIPv6 || c.signedIn() {
		t.Errorf("defaults = %+v", c)
	}
}

func TestConfigIsSavedReadableByOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	c := defaultConfig()
	c.Provider, c.Token = ProviderNordVPN, "secret"
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfig(dir)
	if err != nil || got.Token != "secret" {
		t.Fatalf("loaded %+v, %v", got, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	st, err := os.Stat(filepath.Join(dir, configFile))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", st.Mode().Perm())
	}
}

func TestConfigWithAppAddsAndRemovesOnce(t *testing.T) {
	c := defaultConfig().withApp("a", true).withApp("b", true).withApp("a", true)
	if len(c.Apps) != 2 || !c.hasApp("a") || !c.hasApp("b") {
		t.Fatalf("apps = %v", c.Apps)
	}
	if c = c.withApp("a", false); c.hasApp("a") || len(c.Apps) != 1 {
		t.Errorf("apps = %v", c.Apps)
	}
}

func writeState(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestADamagedConfigIsRestoredFromItsBackup(t *testing.T) {
	for name, damage := range map[string]func(path string) error{
		"cut short": func(p string) error { return os.WriteFile(p, []byte("{"), 0o600) },
		"empty":     func(p string) error { return os.WriteFile(p, nil, 0o600) },
		"missing":   os.Remove,
	} {
		dir := t.TempDir()
		c := defaultConfig().withApp("a", true)
		c.Provider, c.Token = ProviderNordVPN, "secret"
		if err := c.save(dir); err != nil {
			t.Fatal(err)
		}
		if err := damage(filepath.Join(dir, configFile)); err != nil {
			t.Fatal(err)
		}
		got, err := loadConfig(dir)
		if err != nil || got.Token != "secret" || !got.hasApp("a") {
			t.Errorf("%s: loaded %+v, %v", name, got, err)
		}
		if got, err := readConfig(filepath.Join(dir, configFile)); err != nil || got.Token != "secret" {
			t.Errorf("%s: config.json not repaired: %+v, %v", name, got, err)
		}
	}
}

func TestAnUnreadableConfigIsNotTakenForSignedOut(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	c, err := loadConfig(dir)
	if !errors.Is(err, ErrConfigUnreadable) || c.signedIn() || !c.KillSwitch {
		t.Errorf("no backup: config %+v, err %v", c, err)
	}
	writeState(t, dir, configBackup, "")
	if _, err := loadConfig(dir); !errors.Is(err, ErrConfigUnreadable) {
		t.Errorf("damaged backup: err %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, configFile)); err != nil || string(data) != "{" {
		t.Errorf("the damaged file was changed: %q, %v", data, err)
	}
}

func TestSigningOutLeavesNoTokenInTheBackup(t *testing.T) {
	dir := t.TempDir()
	c := defaultConfig()
	c.Provider, c.Token = ProviderNordVPN, "secret"
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	c.Provider, c.Token = "", ""
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{configFile, configBackup} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(data), "secret") {
			t.Errorf("%s: %s, %v", name, data, err)
		}
	}
}

func TestAConfigWithoutVersionIsMigrated(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, `{"provider":"nordvpn","token":"secret","apps":["a"],"killSwitch":false,"blockIPv6":true}`)
	c, err := loadConfig(dir)
	if err != nil || c.Version != 1 || c.Token != "secret" || !c.hasApp("a") || c.KillSwitch || !c.BlockIPv6 {
		t.Fatalf("loaded %+v, %v", c, err)
	}
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if err != nil || !strings.Contains(string(data), `"version": 1`) {
		t.Errorf("saved %s, %v", data, err)
	}
}

func TestStaleTemporaryFilesAreRemovedButNotTheBackup(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{configFile, configBackup, configFile + ".12345", "server.log"} {
		writeState(t, dir, name, "{}")
	}
	removeStaleTemps(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if got := strings.Join(left, " "); got != "config.json config.json.bak server.log" {
		t.Errorf("left: %s", got)
	}
}

func TestAppsStayBlockedAfterAStopOnlyWithTheKillSwitch(t *testing.T) {
	on := defaultConfig().withApp("a", true)
	on.Provider = ProviderNordVPN
	noKill, noApps, signedOut := on, on.withApp("a", false), on
	noKill.KillSwitch = false
	signedOut.Provider = ""
	if !on.blocksWhenStopped() {
		t.Error("kill switch on with an app: must block")
	}
	for name, c := range map[string]Config{"kill switch off": noKill, "no app": noApps, "signed out": signedOut} {
		if c.blocksWhenStopped() {
			t.Errorf("%s: must not block", name)
		}
	}
}

func TestSettingsFromANewerVersionAreNotReadAsOurs(t *testing.T) {
	dir := t.TempDir()
	newer := `{"version":2,"accounts":[{"provider":"nordvpn"}]}`
	for name, backup := range map[string]string{
		"the same backup": newer, "an older backup, signed out": `{"version":1,"provider":""}`, "a damaged backup": "{",
	} {
		writeState(t, dir, configFile, newer)
		writeState(t, dir, configBackup, backup)
		if _, err := loadConfig(dir); !errors.Is(err, ErrConfigUnreadable) || !errors.Is(err, errNewerConfig) {
			t.Errorf("%s: err = %v, want ErrConfigUnreadable", name, err)
		}
		for file, want := range map[string]string{configFile: newer, configBackup: backup} {
			if data, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(data) != want {
				t.Errorf("%s: %s was changed: %s, %v", name, file, data, err)
			}
		}
	}
}
