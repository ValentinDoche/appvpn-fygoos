package appvpn

import (
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestTheRegistryKnowsTheProvidersOfTheDesign(t *testing.T) {
	var ids []string
	for _, p := range registry {
		if p.name == "" || len(p.protocols) == 0 || !slices.Contains([]signKind{signToken, signFile, signKey, signLogin}, p.sign) {
			t.Errorf("incomplete: %+v", p)
		}
		if slices.Contains(ids, p.id) {
			t.Errorf("%s twice", p.id)
		}
		ids = append(ids, p.id)
	}
	want := []string{"protonvpn", "surfshark", "expressvpn", "nordvpn", "pia", "ipvanish", "cyberghost", "wireguard", "openvpn"}
	if !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func TestEveryProviderThatWorksIsInTheRegistry(t *testing.T) {
	for id := range newProviders(http.DefaultClient) {
		if findProvider(id).sign == "" {
			t.Errorf("%s is not in the registry", id)
		}
	}
}

func TestTheSignInShowsTheWorkingProvidersFirstAndNotTheHiddenOnes(t *testing.T) {
	want := []ProviderChoice{
		{ID: "protonvpn", Name: "Proton VPN", Sign: signFile},
		{ID: "surfshark", Name: "Surfshark", Sign: signKey},
		{ID: "nordvpn", Name: "NordVPN", Sign: signToken},
		{ID: "pia", Name: "Private Internet Access", Sign: signLogin},
		{ID: "ipvanish", Name: "IPVanish", Sign: signFile},
		{ID: "wireguard", Name: "WireGuard file", Sign: signFile},
	}
	if got := providerChoices(newProviders(http.DefaultClient)); !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

// The names are those of the tiles in design/COPY.md, in the same order.
func TestTheNamesOfTheProvidersAreThoseOfTheDesign(t *testing.T) {
	design, err := os.ReadFile("../../design/COPY.md")
	if err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, row := range regexp.MustCompile(`(?m)^\| signin\.\w+ \| ([^|]+) \| (?:"Soon" )?tile\b`).FindAllStringSubmatch(string(design), -1) {
		if row[1] != "Soon" { // the mark, not a name
			want = append(want, row[1])
		}
	}
	for _, c := range providerChoices(newProviders(http.DefaultClient)) {
		got = append(got, c.Name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("shown: %q, the design has %q", got, want)
	}
	hidden := regexp.MustCompile(`\. ([^.]+) are not shown\.`).FindSubmatch(design)
	if hidden == nil {
		t.Fatal("no hidden provider in the design")
	}
	want, got = strings.Split(strings.Replace(string(hidden[1]), " and ", ", ", 1), ", "), nil
	for _, p := range registry {
		if p.hidden {
			got = append(got, strings.TrimSuffix(p.name, " file"))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("hidden: %q, the design has %q", got, want)
	}
}

func TestAProviderIsNoLongerSoonNorHiddenOnceItWorks(t *testing.T) {
	got := providerChoices(map[string]Provider{"surfshark": nil, "openvpn": nil})
	want := []ProviderChoice{{ID: "surfshark", Name: "Surfshark", Sign: signKey}, {ID: "openvpn", Name: "OpenVPN file", Sign: signFile}}
	if len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("got %+v", got)
	}
}

// fileProviders are those that take a WireGuard file, of a brand or not.
var fileProviders = []string{ProviderProton, ProviderIPVanish, ProviderWireGuard}

func TestAProviderShownButThatDoesNotWorkYetIsSoon(t *testing.T) {
	got := providerChoices(map[string]Provider{ProviderNordVPN: nil})
	if len(got) != 6 || got[0].ID != ProviderNordVPN || got[0].Soon || slices.ContainsFunc(got[1:], func(c ProviderChoice) bool { return !c.Soon }) {
		t.Errorf("got %+v", got)
	}
}

func TestTheProvidersThatTakeAFileShareTheSameOne(t *testing.T) {
	working := newProviders(http.DefaultClient)
	var got []string
	for _, p := range registry {
		if _, ok := working[p.id].(wireGuardFile); ok {
			got = append(got, p.id)
		}
		if cfg := (Config{Provider: p.id}); cfg.asksFile() != (p.sign == signFile) || cfg.asksKey() != (p.sign == signKey) {
			t.Errorf("%s: %+v", p.id, p)
		}
	}
	if !slices.Equal(got, fileProviders) {
		t.Errorf("got %q", got)
	}
}

func TestAnUnknownProviderHasItsIdAsName(t *testing.T) {
	if got := (Config{Provider: "newer"}).providerName(); got != "newer" {
		t.Errorf("got %q", got)
	}
}
