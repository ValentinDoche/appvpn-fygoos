//go:build linux

package appvpn

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The samples of testdata/states are what the window is built against.
func TestTheSampleStatesHaveTheShapeOfTheAPI(t *testing.T) {
	paths, err := filepath.Glob("testdata/states/*.json")
	if err != nil || len(paths) != 30 {
		t.Fatalf("%d samples, err %v", len(paths), err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var v View
			dec := json.NewDecoder(bytes.NewReader(data))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&v); err != nil {
				t.Fatal(err)
			}
			// Written again, it is the same: no field is missing either.
			again, err := json.MarshalIndent(v, "", "  ")
			if err != nil || string(again)+"\n" != string(data) {
				t.Errorf("the API would send (err %v):\n%s", err, again)
			}

			var name string
			var choices []ProviderChoice
			if v.SignedIn {
				name = findProvider(v.Provider).name
			} else {
				choices = providerChoices(newProviders(http.DefaultClient))
			}
			if v.ProviderName != name || !slices.Equal(v.Providers, choices) {
				t.Errorf("provider %q, choices %+v, the code says %q and %+v", v.ProviderName, v.Providers, name, choices)
			}

			f := protectionFacts{state: v.Status.State, killSwitch: v.KillSwitch, rules: !v.RulesFailed,
				leaking: v.Leak != nil && v.Leak.Error == "" && v.Leak.verdict() == verdictLeak}
			for _, a := range v.Apps {
				if v.SignedIn && (a.Selected || a.Recovered) {
					f.apps++
					f.users++
				}
			}
			if got := f.overall(); v.Protection != got {
				t.Errorf("protection %s, the code says %s", v.Protection, got)
			}
			for _, a := range v.Apps {
				a.UID = 1
				if got := f.app(a); a.Protection != got {
					t.Errorf("%s: protection %s, the code says %s", a.Name, a.Protection, got)
				}
			}
		})
	}
}
