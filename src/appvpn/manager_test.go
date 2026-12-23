//go:build linux

package appvpn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	if err := m.saveLocked(cfg); err != nil || m.lost {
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
	m.cfg = m.cfg.withApp("mine", true)
	m.resolveAppsLocked()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m.resolveAppsLocked()
	list := m.selectedApps(m.cfg)
	if len(list) != 1 || list[0].UID != os.Getuid() || !list[0].Missing || len(m.missing) != 1 {
		t.Errorf("selected %+v, missing %v", list, m.missing)
	}
	if v := m.View(true); len(v.Apps) != 1 || !v.Apps[0].Selected || !v.Apps[0].Missing {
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
