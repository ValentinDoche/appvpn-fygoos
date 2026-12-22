package appvpn

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

func TestSelectedAppsKeepTheirLastKnownUID(t *testing.T) {
	unreadable := errors.New("no var folder")
	installed := func(uids map[string]int) func(string) (int, error) {
		return func(name string) (int, error) {
			if uid, ok := uids[name]; ok {
				return uid, nil
			}
			return 0, unreadable
		}
	}
	last := map[string]int{"a": 901, "b": 902}
	for _, c := range []struct {
		name    string
		apps    []string
		found   map[string]int
		uids    map[string]int
		missing []string
	}{
		{"nothing changed", []string{"a", "b"}, map[string]int{"a": 901, "b": 902}, map[string]int{"a": 901, "b": 902}, nil},
		{"an app being updated", []string{"a", "b"}, map[string]int{"b": 902}, map[string]int{"a": 901, "b": 902}, []string{"a"}},
		{"nothing can be read", []string{"a", "b"}, nil, map[string]int{"a": 901, "b": 902}, []string{"a", "b"}},
		{"an app reinstalled with a new user", []string{"a", "b"}, map[string]int{"a": 950, "b": 902}, map[string]int{"a": 950, "b": 902}, nil},
		{"an app never seen", []string{"c"}, nil, map[string]int{}, []string{"c"}},
		{"an app turned off", []string{"b"}, map[string]int{"a": 901, "b": 902}, map[string]int{"b": 902}, nil},
		{"an app that became a Docker app", []string{"a"}, map[string]int{"a": 0}, map[string]int{}, nil},
	} {
		uids, missing := resolveUIDs(c.apps, last, installed(c.found))
		if !maps.Equal(uids, c.uids) || !slices.Equal(missing, c.missing) {
			t.Errorf("%s: uids %v, missing %v, want %v, %v", c.name, uids, missing, c.uids, c.missing)
		}
	}
	if !maps.Equal(last, map[string]int{"a": 901, "b": 902}) {
		t.Errorf("the previous UIDs were changed: %v", last)
	}
}

func TestLastKnownUIDsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	c := defaultConfig().withApp("b", true).withApp("a", true)
	c.AppUIDs = map[string]int{"a": 901, "b": 902}
	if err := c.save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfig(dir)
	if err != nil || !slices.Equal(got.uidList(), []int{902, 901}) {
		t.Errorf("uids = %v, %v", got.uidList(), err)
	}
}
