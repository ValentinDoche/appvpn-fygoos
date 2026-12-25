package appvpn

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	removeStaleTemps(dir, configFile)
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

// Written by 0.4.0, byte for byte.
const (
	config040Token = `{
  "version": 1,
  "provider": "nordvpn",
  "token": "secret",
  "country": "FR",
  "city": "Paris",
  "apps": [
    "prowlarr"
  ],
  "appUids": {
    "prowlarr": 958
  },
  "killSwitch": true,
  "blockIPv6": false
}`
	config040File = `{
  "version": 1,
  "provider": "wireguard",
  "conf": "[Interface]\nPrivateKey = x\n",
  "confName": "office-fr.conf",
  "country": "",
  "city": "",
  "apps": [],
  "recoveredUids": [
    959
  ],
  "killSwitch": false,
  "blockIPv6": true
}`
)

func TestAConfigOf040IsReadAndWrittenUnchanged(t *testing.T) {
	for text, want := range map[string]Config{
		config040Token: {Version: 1, Provider: "nordvpn", Credentials: Credentials{Token: "secret"}, Country: "FR", City: "Paris",
			Apps: []string{"prowlarr"}, AppUIDs: map[string]int{"prowlarr": 958}, KillSwitch: true},
		config040File: {Version: 1, Provider: "wireguard", Credentials: Credentials{Conf: "[Interface]\nPrivateKey = x\n", ConfName: "office-fr.conf"},
			Apps: []string{}, RecoveredUIDs: []int{959}, BlockIPv6: true},
	} {
		dir := t.TempDir()
		writeState(t, dir, configFile, text)
		c, err := loadConfig(dir)
		if err != nil || !reflect.DeepEqual(c, want) {
			t.Fatalf("loaded %+v, %v, want %+v", c, err, want)
		}
		if err := c.save(dir); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(filepath.Join(dir, configFile)); err != nil || string(data) != text {
			t.Errorf("saved %s, %v", data, err)
		}
	}
}

// The fields of the settings as 0.5.0 knows them: it drops the others when it
// saves.
type config050 struct {
	Version       int            `json:"version"`
	Provider      string         `json:"provider"`
	Token         string         `json:"token,omitempty"`
	Conf          string         `json:"conf,omitempty"`
	ConfName      string         `json:"confName,omitempty"`
	Country       string         `json:"country"`
	City          string         `json:"city"`
	LocationOf    string         `json:"locationOf,omitempty"`
	Apps          []string       `json:"apps"`
	AppUIDs       map[string]int `json:"appUids,omitempty"`
	RecoveredUIDs []int          `json:"recoveredUids,omitempty"`
	KillSwitch    bool           `json:"killSwitch"`
	BlockIPv6     bool           `json:"blockIPv6"`
}

func TestAConfigGoesTo050AndBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, configFile)
	saved := func(v any) string { // as 0.5.0 does
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		writeState(t, dir, configFile, string(data))
		return string(data)
	}
	text := saved(config050{Version: 1, Provider: "nordvpn", Token: "secret", Country: "FR", Apps: []string{"a"}, AppUIDs: map[string]int{"a": 958}, KillSwitch: true})
	c, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != text {
		t.Errorf("a file of 0.5.0 is written as %s, %v", data, err)
	}

	c = c.withCredentials(ProviderPIA, Credentials{Username: "p1", Password: " x "})
	c.Country, c.City = "US", "Chicago"
	c.portSettings = portSettings{PortForward: true, PortPayload: "cGF5", PortSignature: "c2ln", QBittorrent: true, QBittorrentAddress: "127.0.0.1:48080"}
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := loadConfig(dir); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("loaded %+v, %v, want %+v", got, err, c)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var old config050
	if err := json.Unmarshal(data, &old); err != nil || old.Version != 1 || old.Provider != "pia" {
		t.Fatalf("0.5.0 reads %+v, %v", old, err) // a provider without its code: the apps stay blocked
	}
	saved(old)
	want := c
	want.Credentials, want.portSettings = Credentials{}, portSettings{} // off, on the safe side
	if got, err := loadConfig(dir); err != nil || !reflect.DeepEqual(got, want) || !got.blocksWhenStopped() {
		t.Errorf("back from 0.5.0: %+v, %v, want %+v", got, err, want)
	}
}

func TestTheNewProvidersGoTo050AndBack(t *testing.T) {
	for provider, c := range map[string]struct{ given, back Credentials }{
		ProviderSurfshark: {Credentials{Key: "k"}, Credentials{}}, // not known there: to enter again
		ProviderProton:    {Credentials{Conf: "c", ConfName: "fr.conf"}, Credentials{Conf: "c", ConfName: "fr.conf"}},
		ProviderIPVanish:  {Credentials{Conf: "c"}, Credentials{Conf: "c"}},
		// Its login is to enter again.
		ProviderOpenVPN: {Credentials{Conf: "c", ConfName: "fr.ovpn", Username: "u", Password: " p "}, Credentials{Conf: "c", ConfName: "fr.ovpn"}},
	} {
		dir := t.TempDir()
		cfg := defaultConfig().withApp("a", true).withCredentials(provider, c.given)
		cfg.Country, cfg.City = "FR", "Paris"
		if err := cfg.save(dir); err != nil {
			t.Fatal(err)
		}
		if got, err := loadConfig(dir); err != nil || !reflect.DeepEqual(got, cfg) || got.Version != 1 {
			t.Errorf("%s: loaded %+v, %v", provider, got, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, configFile))
		if err != nil {
			t.Fatal(err)
		}
		var old config050
		if err := json.Unmarshal(data, &old); err != nil || old.Version != 1 || old.Provider != provider {
			t.Fatalf("%s: 0.5.0 reads %+v, %v", provider, old, err)
		}
		if data, err = json.MarshalIndent(old, "", "  "); err != nil {
			t.Fatal(err)
		}
		writeState(t, dir, configFile, string(data))
		cfg.Credentials = c.back
		if got, err := loadConfig(dir); err != nil || !reflect.DeepEqual(got, cfg) || !got.blocksWhenStopped() {
			t.Errorf("%s: back from 0.5.0: %+v, %v", provider, got, err)
		}
	}
}

func TestOnlyWhatTheProviderAsksForIsSaved(t *testing.T) {
	all := Credentials{Token: "t", Username: "u", Password: "p", Key: "k", Conf: "c", ConfName: "fr.conf"}
	for provider, want := range map[string]Credentials{
		ProviderNordVPN: {Token: "t"}, ProviderPIA: {Username: "u", Password: "p"}, ProviderWireGuard: {Conf: "c", ConfName: "fr.conf"},
		ProviderExpress:   {Conf: "c", ConfName: "fr.conf", Username: "u", Password: "p"},
		ProviderSurfshark: {Key: "k"}, ProviderProton: {Conf: "c", ConfName: "fr.conf"}, ProviderIPVanish: {Conf: "c", ConfName: "fr.conf"},
	} {
		if got := defaultConfig().withCredentials(provider, all).Credentials; got != want {
			t.Errorf("%s: %+v", provider, got)
		}
	}
}

func TestASignOutErasesEveryCredential(t *testing.T) {
	c := defaultConfig()
	c.Provider = ProviderWireGuard
	eachCredential(t, func(name string) { credentialField(&c.Credentials, name).SetString("canary-" + name) })
	dir := t.TempDir()
	if err := c.withoutCredentials().save(dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, configFile)); err != nil || strings.Contains(string(data), "canary") {
		t.Errorf("signed out: %s, %v", data, err)
	}
	if got, err := loadConfig(dir); err != nil || got.signedIn() {
		t.Errorf("signed out: %+v, %v", got, err)
	}
}

func TestASignInReplacesEveryCredential(t *testing.T) {
	eachCredential(t, func(name string) {
		c := defaultConfig()
		c.Provider = ProviderNordVPN
		credentialField(&c.Credentials, name).SetString("old")
		if got := c.withCredentials(ProviderNordVPN, Credentials{}); got.Credentials != (Credentials{}) {
			t.Errorf("%s is kept: %+v", name, got.Credentials)
		}
	})
}

func credentialField(c *Credentials, name string) reflect.Value {
	return reflect.ValueOf(c).Elem().FieldByName(name)
}

// eachCredential calls f with the name of each field of Credentials.
func eachCredential(t *testing.T, f func(name string)) {
	t.Helper()
	for _, field := range reflect.VisibleFields(reflect.TypeFor[Credentials]()) {
		if field.Type.Kind() != reflect.String {
			t.Fatalf("%s is not a string", field.Name)
		}
		f(field.Name)
	}
}

func TestTheLocationGoesWithItsProvider(t *testing.T) {
	nord := defaultConfig()
	nord.Provider, nord.Country, nord.City = ProviderNordVPN, "FR", "Paris"
	out040 := nord // signed out by 0.4.0, which does not say whose location it is
	out040.Provider = ""
	surfshark := nord.withCredentials("surfshark", Credentials{})
	surfshark.Country, surfshark.City = "CH", "Zurich"
	for name, c := range map[string]struct {
		cfg      Config
		provider string
		want     Location
	}{
		"new token":                         {nord, ProviderNordVPN, Location{Country: "FR", City: "Paris"}},
		"another provider":                  {nord, "surfshark", Location{}},
		"a file":                            {nord, ProviderWireGuard, Location{}},
		"signed out, same provider":         {nord.withoutCredentials(), ProviderNordVPN, Location{Country: "FR", City: "Paris"}},
		"signed out, another provider":      {nord.withoutCredentials(), "surfshark", Location{}},
		"signed out twice":                  {nord.withoutCredentials().withoutCredentials(), "surfshark", Location{}},
		"signed out by 0.4.0":               {out040, ProviderNordVPN, Location{Country: "FR", City: "Paris"}},
		"signed out by 0.4.0, another":      {out040, "surfshark", Location{}},
		"back to NordVPN":                   {surfshark, ProviderNordVPN, Location{}},
		"back to NordVPN, after a sign-out": {surfshark.withoutCredentials(), ProviderNordVPN, Location{}},
	} {
		got := c.cfg.withCredentials(c.provider, Credentials{})
		if got.location() != c.want || got.Provider != c.provider || got.LocationOf != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestThePortSettingsGoWithTheirAccount(t *testing.T) {
	c := defaultConfig().withCredentials(ProviderPIA, Credentials{Username: "p1", Password: "x"})
	c.portSettings = portSettings{PortForward: true, PortPayload: "cGF5", PortSignature: "c2ln", QBittorrent: true, QBittorrentAddress: "127.0.0.1:48080"}
	noClaim := c.portSettings
	noClaim.setClaim(portClaim{})
	for name, got := range map[string]struct{ got, want portSettings }{
		"the same account": {c.withCredentials(ProviderPIA, c.Credentials).portSettings, c.portSettings},
		"another password": {c.withCredentials(ProviderPIA, Credentials{Username: "p1", Password: "y"}).portSettings, noClaim},
		"another provider": {c.withCredentials(ProviderNordVPN, Credentials{Token: "t"}).portSettings, portSettings{}},
		"signed out":       {c.withoutCredentials().portSettings, portSettings{}},
	} {
		if got.got != got.want {
			t.Errorf("%s: %+v, want %+v", name, got.got, got.want)
		}
	}
	dir := t.TempDir()
	for _, cfg := range []Config{c, c.withoutCredentials()} {
		if err := cfg.save(dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{configFile, configBackup} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.Contains(string(data), "cGF5") || strings.Contains(string(data), "c2ln") {
			t.Errorf("%s after a sign-out: %s, %v", name, data, err)
		}
	}
}

// oneApp is signed in with one app, not readable: its last known user is used.
func oneApp() Config {
	cfg := defaultConfig()
	cfg.Provider, cfg.Token = ProviderNordVPN, "test"
	cfg.Apps, cfg.AppUIDs = []string{"mine"}, map[string]int{"mine": 21001}
	return cfg
}
