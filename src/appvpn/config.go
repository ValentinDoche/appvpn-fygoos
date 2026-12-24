package appvpn

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

const (
	configFile   = "config.json"
	configBackup = "config.json.bak" // same content, read when configFile is damaged
	// configVersion is raised only when an older App VPN would misread the file:
	// it then refuses it. A new optional field does not need it.
	configVersion = 1
)

// ErrConfigUnreadable: neither the config nor its backup can be read. What
// the user chose is unknown, which is not the same as signed out.
var ErrConfigUnreadable = errors.New("the saved settings cannot be read")

// errNewerConfig: written by a newer App VPN, after a downgrade. Its fields may
// have another meaning: read as ours, it could look signed out, which removes
// the rules.
var errNewerConfig = errors.New("written by a newer version of App VPN")

// Config is what the user chose. Saved as <state>/config.json, readable by
// root only: it holds the credentials.
type Config struct {
	Version  int    `json:"version"`
	Provider string `json:"provider"` // "" when signed out
	// Changed by withCredentials and withoutCredentials only, saved as fields
	// of the config.
	Credentials
	portSettings
	Country string `json:"country"` // code, "" = recommended
	City    string `json:"city"`    // "" = fastest
	// LocationOf is the provider of the location above, while signed out.
	LocationOf string   `json:"locationOf,omitempty"`
	Apps       []string `json:"apps"` // appnames
	// AppUIDs is the last known UID of each selected app: it stays blocked
	// while the app cannot be read. Never changed in place (copies share it).
	AppUIDs map[string]int `json:"appUids,omitempty"`
	// RecoveredUIDs are the users found in the network rules after the settings
	// were lost: they keep their rules until their app is selected again.
	RecoveredUIDs []int `json:"recoveredUids,omitempty"`
	KillSwitch    bool  `json:"killSwitch"`
	BlockIPv6     bool  `json:"blockIPv6"`
}

// portSettings are those of the port forwarding, saved as fields of the config. All
// go with the provider.
type portSettings struct {
	PortForward bool `json:"portForward,omitempty"`
	// What gives the same port again, see portClaim. Secrets.
	PortPayload   string `json:"portPayload,omitempty"`
	PortSignature string `json:"portSignature,omitempty"`
	// QBittorrent: give the port to the qBittorrent whose web interface is at
	// QBittorrentAddress ("": defaultQBittorrent).
	QBittorrent        bool   `json:"qbittorrent,omitempty"`
	QBittorrentAddress string `json:"qbittorrentAddress,omitempty"`
}

func (p portSettings) claim() portClaim { return portClaim{p.PortPayload, p.PortSignature} }

func (p *portSettings) setClaim(c portClaim) { p.PortPayload, p.PortSignature = c.Payload, c.Signature }

func (p portSettings) qbittorrentAddress() string {
	return cmp.Or(p.QBittorrentAddress, defaultQBittorrent)
}

func defaultConfig() Config {
	return Config{Version: configVersion, KillSwitch: true, BlockIPv6: true}
}

// migrate brings a config written by an older version up to date.
func migrate(c Config) Config {
	if c.Version < 1 {
		c.Version = 1 // up to 0.1.0 there was no version; the fields are the same
	}
	return c
}

func (c Config) signedIn() bool { return c.Provider != "" }

// blocksWhenStopped reports whether the apps stay blocked while App VPN is
// not running.
func (c Config) blocksWhenStopped() bool {
	return c.signedIn() && c.KillSwitch && len(c.Apps)+len(c.RecoveredUIDs) > 0
}

// ipv6Blocked: the kill switch blocks IPv6 too, whatever the option.
func (c Config) ipv6Blocked() bool { return c.KillSwitch || c.BlockIPv6 }

// withCredentials returns the config signed in to a provider. The places of
// another provider have other names: the location is not kept.
func (c Config) withCredentials(provider string, cr Credentials) Config {
	before := c.Provider
	if !c.signedIn() {
		before = c.LocationOf
		if before == "" {
			before = ProviderNordVPN // up to 0.4.0, the only one with locations
		}
	}
	if provider != before {
		c.Country, c.City = "", ""
	}
	old := c
	c.Provider, c.Credentials, c.LocationOf = provider, cr.of(findProvider(provider).sign), ""
	switch {
	case provider != old.Provider:
		c.portSettings = portSettings{}
	case c.credentials() != old.credentials():
		c.setClaim(portClaim{}) // it is the one of the old account
	}
	return c
}

// withoutCredentials returns the config signed out. The location is kept for a
// sign-in to the same provider.
func (c Config) withoutCredentials() Config {
	if c.signedIn() && c.Country != "" {
		c.LocationOf = c.Provider
	}
	c.Provider, c.Credentials, c.portSettings = "", Credentials{}, portSettings{}
	return c
}

// credentials are those the provider gets: the name of a file changes nothing.
func (c Config) credentials() Credentials {
	cr := c.Credentials
	cr.ConfName = ""
	return cr
}

// maxFileName is how many characters of a file's name are kept.
const maxFileName = 64

// cleanFileName is the name alone, without the folders nor any character that
// is not shown.
func cleanFileName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name[strings.LastIndexAny(name, "/\\")+1:]))
	if r := []rune(name); len(r) > maxFileName {
		name = strings.TrimSpace(string(r[:maxFileName]))
	}
	return name
}

// providerName is the name to show of the current provider.
func (c Config) providerName() string { return findProvider(c.Provider).name }

// asksLogin: the current provider asks for a user name and a password.
func (c Config) asksLogin() bool { return findProvider(c.Provider).sign == signLogin }

// asksFile: the current provider asks for a file, WireGuard or OpenVPN, of any
// brand.
func (c Config) asksFile() bool {
	return findProvider(c.Provider).sign == signFile || c.asksOpenVPN()
}

// asksOpenVPN: the current provider asks for an OpenVPN file.
func (c Config) asksOpenVPN() bool { return findProvider(c.Provider).sign == signFileLogin }

// protocol is the name to show of the one in use, "" for none.
func (c Config) protocol() string {
	if p := findProvider(c.Provider).protocols; len(p) > 0 {
		return p[0]
	}
	return ""
}

// completed adds what a sign-in to the current provider left out: the file or
// the login of an OpenVPN file can be replaced alone.
func (c Config) completed(provider string, cr Credentials) Credentials {
	if c.Provider != provider || !c.asksOpenVPN() {
		return cr
	}
	if cr.Conf == "" {
		cr.Conf, cr.ConfName = c.Conf, c.ConfName
	}
	if cr.Username == "" && cr.Password == "" {
		cr.Username, cr.Password = c.Username, c.Password
	}
	return cr
}

// asksKey: the current provider asks for a private key.
func (c Config) asksKey() bool { return findProvider(c.Provider).sign == signKey }

func (c Config) location() Location {
	return Location{Country: c.Country, City: c.City, ForwardsPort: c.PortForward}
}

// hasApp reports whether the app uses the VPN.
func (c Config) hasApp(name string) bool {
	for _, n := range c.Apps {
		if n == name {
			return true
		}
	}
	return false
}

// withApp returns the config with the app added or removed.
func (c Config) withApp(name string, on bool) Config {
	apps := []string{}
	for _, n := range c.Apps {
		if n != name {
			apps = append(apps, n)
		}
	}
	if on {
		apps = append(apps, name)
	}
	c.Apps = apps
	return c
}

// withoutRecovered returns the config once the user chose what to do with the
// app of this user.
func (c Config) withoutRecovered(uid int) Config {
	c.RecoveredUIDs = slices.DeleteFunc(slices.Clone(c.RecoveredUIDs), func(u int) bool { return u == uid })
	return c
}

// loadConfig reads the config, or its backup when it is missing or damaged.
// Without either file the user never signed in: defaults, no error.
func loadConfig(dir string) (Config, error) {
	c, err := readConfig(filepath.Join(dir, configFile))
	if err == nil {
		return c, nil
	}
	if errors.Is(err, errNewerConfig) {
		// Its backup may be older, and say signed out: neither used nor restored.
		return defaultConfig(), fmt.Errorf("%w: %w", ErrConfigUnreadable, err)
	}
	backup, berr := readConfig(filepath.Join(dir, configBackup))
	switch {
	case berr == nil:
		log.Printf("settings: %v: using %s", err, configBackup)
		if err := backup.save(dir); err != nil {
			log.Printf("settings: restore %s: %v", configFile, err)
		}
		return backup, nil
	case errors.Is(err, fs.ErrNotExist) && errors.Is(berr, fs.ErrNotExist):
		return defaultConfig(), nil
	}
	return defaultConfig(), fmt.Errorf("%w: %w; %w", ErrConfigUnreadable, err, berr)
}

func readConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	c := defaultConfig()
	c.Version = 0 // unless the file says otherwise
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if c.Version > configVersion {
		return Config{}, fmt.Errorf("%s: version %d: %w", filepath.Base(path), c.Version, errNewerConfig)
	}
	return migrate(c), nil
}

// save writes the backup, then the config. Both hold the same settings, so
// that signing out leaves no credentials in the backup.
func (c Config) save(dir string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	for _, name := range []string{configBackup, configFile} {
		if err := writeSynced(dir, name, data); err != nil {
			return err
		}
	}
	return nil
}

// writeSynced replaces dir/name through a temporary file (0600), synced
// before and after the rename: a power cut leaves the old or the new file.
func writeSynced(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // folders cannot be synced there (tests only)
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// hasNoConfig: neither the config nor its backup exists, as before the first
// sign-in.
func hasNoConfig(dir string) bool {
	return !slices.ContainsFunc([]string{configFile, configBackup}, func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return !errors.Is(err, fs.ErrNotExist)
	})
}

// removeStaleTemps deletes the temporary files that an interrupted writeSynced of
// dir/name left: those of the config may hold the credentials.
func removeStaleTemps(dir, name string) {
	paths, err := filepath.Glob(filepath.Join(dir, name+".*"))
	if err != nil {
		log.Printf("settings: %v", err)
	}
	for _, path := range paths {
		if filepath.Base(path) == configBackup {
			continue
		}
		if err := os.Remove(path); err != nil {
			log.Printf("settings: %v", err)
		}
	}
}
