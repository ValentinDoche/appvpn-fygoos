package appvpn

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// App is an installed FygoOS app that runs as its own user (run-as:
// package). Apps that run as root cannot be told apart from the system and
// are not listed.
type App struct {
	Name    string `json:"name"`  // appname
	Title   string `json:"title"` // display_name
	User    string `json:"user"`
	UID     int    `json:"-"`
	GID     int    `json:"-"`
	Running bool   `json:"running"`
	// Docker: the app runs in a container. Its traffic goes through Docker,
	// not its package user, so it cannot use the VPN.
	Docker bool `json:"docker"`
	// Missing: a selected app that cannot be read now (being updated, volume
	// not mounted, uninstalled); UID is the last known one.
	Missing bool `json:"missing,omitempty"`
}

// usesDocker reports whether the package declares a Docker project
// (config/resource "docker-project").
func usesDocker(appDir string) bool {
	data, err := os.ReadFile(filepath.Join(appDir, "config", "resource"))
	return err == nil && strings.Contains(string(data), `"docker-project"`)
}

// i18nFiles are tried in order to translate ${section.key} values.
var i18nFiles = []string{"en-US", "en", "en_US"}

// appTitle is the manifest's display_name, translated through the app's
// i18n files when it is a ${section.key} reference; the appname otherwise.
func appTitle(appDir, name string) string {
	title := unquote(iniValue(filepath.Join(appDir, "manifest"), "", "display_name"))
	if strings.HasPrefix(title, "${") && strings.HasSuffix(title, "}") {
		section, key, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(title, "${"), "}"), ".")
		title = ""
		for _, lang := range i18nFiles {
			if t := unquote(iniValue(filepath.Join(appDir, "i18n", lang), section, key)); t != "" {
				title = t
				break
			}
		}
	}
	if title == "" || strings.Contains(title, "${") {
		return name
	}
	return title
}

// iniValue reads key in section ("" = before any section) of a key=value file.
func iniValue(path, section, key string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	current := ""
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && current == section && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func missingApp(name string, uid int) App {
	return App{Name: name, Title: name, User: strconv.Itoa(uid), UID: uid, Missing: true}
}
