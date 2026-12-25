package appvpn

import (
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
		for line := range strings.SplitSeq(string(data), "\n") {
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
