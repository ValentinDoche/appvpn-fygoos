//go:build linux

package appvpn

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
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

// errNoAppUser: the app's var folder belongs to root. That is an app that
// runs as root, or one being installed.
var errNoAppUser = errors.New("no user of its own")

// appOwner is the owner of the app's var folder: the app's user.
func appOwner(dir, name string) (uid, gid int, err error) {
	var st syscall.Stat_t
	path := filepath.Join(dir, name, "var")
	if err := syscall.Stat(path, &st); err != nil {
		return 0, 0, fmt.Errorf("%s: %w", path, err)
	}
	if st.Uid == 0 {
		return 0, 0, fmt.Errorf("%s: %w", name, errNoAppUser)
	}
	return int(st.Uid), int(st.Gid), nil
}

// vpnUID is the UID to send through the VPN for an app: 0 for a Docker app.
func vpnUID(dir, name string) (int, error) {
	uid, _, err := appOwner(dir, name)
	if err != nil || usesDocker(filepath.Join(dir, name)) {
		return 0, err
	}
	return uid, nil
}

// readApp describes an installed app. Its title is in its manifest when
// there is one.
func readApp(dir, name string, running map[int]bool) (App, error) {
	uid, gid, err := appOwner(dir, name)
	if err != nil {
		return App{}, err
	}
	app := App{Name: name, User: strconv.Itoa(uid), UID: uid, GID: gid, Running: running[uid]}
	if u, err := user.LookupId(app.User); err == nil {
		app.User = u.Username
		if gid, err := strconv.Atoi(u.Gid); err == nil {
			app.GID = gid
		}
	}
	app.Title = appTitle(filepath.Join(dir, name), name)
	app.Docker = usesDocker(filepath.Join(dir, name))
	return app, nil
}

// listApps reads the apps folder (/var/apps). Apps without a user of their
// own are left out.
func listApps(dir, self string) ([]App, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	running := runningUIDs()
	var apps []App
	for _, e := range entries {
		name := e.Name()
		if name == self || strings.HasPrefix(name, ".") {
			continue
		}
		if app, err := readApp(dir, name, running); err == nil {
			apps = append(apps, app)
		}
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Title) < strings.ToLower(apps[j].Title) })
	return apps, nil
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

// runningUIDs lists the real UIDs of running processes.
func runningUIDs() map[int]bool {
	res := map[int]bool{}
	paths, err := filepath.Glob("/proc/[0-9]*/status")
	if err != nil {
		return res
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // the process ended
		}
		for _, line := range strings.Split(string(data), "\n") {
			if f := strings.Fields(line); len(f) > 1 && f[0] == "Uid:" {
				if uid, err := strconv.Atoi(f[1]); err == nil {
					res[uid] = true
				}
				break
			}
		}
	}
	return res
}
