//go:build linux

package appvpn

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithoutItsSettingsAppVPNOnlyAcceptsASignIn(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, configFile, "{")
	m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	if !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("err = %v", err)
	}
	off := false
	if err := m.SetOptions(&off, nil); !errors.Is(err, ErrSignInFirst) {
		t.Errorf("options: err = %v, want ErrSignInFirst", err)
	}
	cfg := m.cfg
	cfg.Provider, cfg.Token = ProviderNordVPN, "secret"
	locked(m, func() { err = m.saveLocked(cfg) })
	if err != nil || m.lost {
		t.Errorf("sign-in: lost %v, err %v", m.lost, err)
	}
}

func TestAnUpdatedAppKeepsItsUIDAndStaysInTheList(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("files created by root are owned by root")
	}
	apps := t.TempDir()
	m, err := New(Options{StateDir: t.TempDir(), AppsDir: apps, AppName: "appvpn"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(apps, "mine", "var")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	locked(m, func() {
		m.cfg = m.cfg.withApp("mine", true)
		m.resolveAppsLocked()
	})
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	locked(m, func() { m.resolveAppsLocked() })
	list := m.selectedApps(m.cfg)
	if len(list) != 1 || list[0].UID != os.Getuid() || !list[0].Missing || len(m.missing) != 1 {
		t.Errorf("selected %+v, missing %v", list, m.missing)
	}
	if v := m.View(); len(v.Apps) != 1 || !v.Apps[0].Selected || !v.Apps[0].Missing {
		t.Errorf("view apps = %+v", v.Apps)
	}
}

func TestSettingsFromANewerVersionLeaveTheRulesInPlace(t *testing.T) {
	dir := t.TempDir()
	newer := `{"version":2,"accounts":[{"provider":"nordvpn"}]}`
	writeState(t, dir, configFile, newer)
	writeState(t, dir, configBackup, `{"version":1,"provider":""}`) // older, signed out
	m, err := New(Options{StateDir: dir, AppsDir: t.TempDir(), AppName: "appvpn"})
	if !errors.Is(err, ErrConfigUnreadable) {
		t.Fatalf("err = %v, want ErrConfigUnreadable", err)
	}
	net := withFakes(t, m)
	m.Start(context.Background())
	expectCalls(t, "start", net.take())
	m.Stop()
	expectCalls(t, "stop", net.take(), "tunnel down")
}

func TestTheEndOfASignInAndAStartWithoutOneAreLogged(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	m, net := fakeManager(t, oneApp())
	net.fail = errors.New("locked")
	m.SignOut()
	if strings.Contains(logged.String(), "network rules removed") {
		t.Errorf("rules that stay are said removed:\n%s", &logged)
	}
	net.fail = nil
	if err := m.SignOut(); err != nil || !strings.Contains(logged.String(), "signed out: network rules removed\n") {
		t.Errorf("%v, log:\n%s", err, &logged)
	}
	m.Start(context.Background())
	m.Stop()
	if !strings.Contains(logged.String(), "signed out: nothing to connect\n") {
		t.Errorf("log:\n%s", &logged)
	}
}
