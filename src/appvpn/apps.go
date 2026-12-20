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
		if title := manifestValue(filepath.Join(dir, name, "manifest"), "display_name"); title != "" {
			app.Title = title
		}
		apps = append(apps, app)
	}
	sort.Slice(apps, func(i, j int) bool { return strings.ToLower(apps[i].Title) < strings.ToLower(apps[j].Title) })
	return apps
}

func manifestValue(path, key string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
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
