package appvpn

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const configFile = "config.json"

// Config is what the user chose. Saved as <state>/config.json, readable by
// root only: it holds the credentials.
type Config struct {
	Provider   string   `json:"provider"` // "" when signed out
	Token      string   `json:"token,omitempty"`
	Conf       string   `json:"conf,omitempty"`
	Country    string   `json:"country"` // code, "" = recommended
	City       string   `json:"city"`    // "" = fastest
	Apps       []string `json:"apps"`    // appnames
	KillSwitch bool     `json:"killSwitch"`
	BlockIPv6  bool     `json:"blockIPv6"`
}

func defaultConfig() Config {
	return Config{KillSwitch: true, BlockIPv6: true}
}

func (c Config) signedIn() bool { return c.Provider != "" }

func (c Config) credentials() Credentials { return Credentials{Token: c.Token, Conf: c.Conf} }

func (c Config) location() Location { return Location{Country: c.Country, City: c.City} }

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

func loadConfig(dir string) (Config, error) {
	c := defaultConfig()
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return defaultConfig(), fmt.Errorf("%s: %w", configFile, err)
	}
	return c, nil
}

// save writes the config to a temporary file (0600), then renames it.
func (c Config) save(dir string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, configFile+".*")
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
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, configFile))
}
