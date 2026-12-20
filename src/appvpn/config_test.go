package appvpn

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestABrokenConfigFallsBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, configFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig(dir)
	if err == nil || c.signedIn() || !c.KillSwitch {
		t.Errorf("config %+v, err %v", c, err)
	}
}
