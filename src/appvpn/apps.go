//go:build linux

package appvpn

import (
	"bufio"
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
}

// listApps reads the apps folder (/var/apps): each app's user owns its var
// folder, and its title is in its manifest when there is one.
func listApps(dir, self string) []App {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	running := runningUIDs()
	var apps []App
	for _, e := range entries {
		name := e.Name()
		if name == self || strings.HasPrefix(name, ".") {
			continue
		}
		var st syscall.Stat_t
		if err := syscall.Stat(filepath.Join(dir, name, "var"), &st); err != nil || st.Uid == 0 {
			continue
		}
		app := App{Name: name, Title: name, User: strconv.Itoa(int(st.Uid)), UID: int(st.Uid), GID: int(st.Gid)}
		app.Running = running[app.UID]
		if u, err := user.LookupId(app.User); err == nil {
			app.User = u.Username
			if gid, err := strconv.Atoi(u.Gid); err == nil {
				app.GID = gid
			}
		}
		app.Title = appTitle(filepath.Join(dir, name), name)
		app.Docker = usesDocker(filepath.Join(dir, name))
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Title) < strings.ToLower(apps[j].Title) })
	return apps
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
