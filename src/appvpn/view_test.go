package appvpn

import (
	"slices"
	"testing"
)

func TestTheAppsAreListedTheProtectedFirstAndDockerLast(t *testing.T) {
	cfg := oneApp()
	cfg.Apps, cfg.AppUIDs, cfg.RecoveredUIDs = []string{"chosen", "gone"}, map[string]int{"chosen": 1003, "gone": 1009}, []int{1004}
	installed := []App{
		{Name: "docker", UID: 1001, Docker: true, Running: true},
		{Name: "free", UID: 1002, Running: true},
		{Name: "chosen", UID: 1003, Running: true},
		{Name: "recovered", UID: 1004, Running: true},
		{Name: "docker2", UID: 1005, Docker: true},
		{Name: "free2", UID: 1006},
	}
	type row struct {
		name                                 string
		selected, recovered, docker, missing bool
		protection                           string
	}
	want := []row{
		{"chosen", true, false, false, false, "protected"},
		{"recovered", false, true, false, false, "protected"},
		{"gone", true, false, false, true, "protected"},
		{"free", false, false, false, false, "off"},
		{"free2", false, false, false, false, "off"},
		{"docker", false, false, true, false, "unsupported"},
		{"docker2", false, false, true, false, "unsupported"},
	}
	var got []row
	for _, a := range appViews(cfg, installed, protectionFacts{state: StateConnected, killSwitch: true, rules: true, apps: 3, users: 3}) {
		got = append(got, row{a.Name, a.Selected, a.Recovered, a.Docker, a.Missing, a.Protection})
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if got := appViews(defaultConfig(), nil, protectionFacts{}); got == nil || len(got) != 0 {
		t.Errorf("no app: %#v, want an empty list, not null in the JSON", got)
	}
}

func TestTheTitleOfAUserIsTheOneOfAProtectedApp(t *testing.T) {
	views := []AppView{
		{App: App{Title: "Free", UID: 1001}},
		{App: App{Title: "Chosen", UID: 1001}, Selected: true}, // the same user
		{App: App{Title: "Recovered", UID: 1002}, Recovered: true},
		{App: App{Title: "Alone", UID: 1003}},
	}
	for uid, want := range map[int]string{1001: "Chosen", 1002: "Recovered", 1003: "", 1004: ""} {
		if got := titleOfUser(views, uid); got != want {
			t.Errorf("%d: %q, want %q", uid, got, want)
		}
	}
}
