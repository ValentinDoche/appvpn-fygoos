package appvpn

import (
	"net/http"
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestTheRegistryKnowsTheProvidersOfTheDesign(t *testing.T) {
	var ids []string
	for _, p := range registry {
		if p.name == "" || len(p.protocols) == 0 || !slices.Contains([]signKind{signToken, signFile, signKey, signLogin, signFileLogin}, p.sign) {
			t.Errorf("incomplete: %+v", p)
		}
		if slices.Contains(ids, p.id) {
			t.Errorf("%s twice", p.id)
		}
		ids = append(ids, p.id)
	}
	want := []string{"protonvpn", "surfshark", "nordvpn", "pia", "expressvpn", "cyberghost", "ipvanish", "wireguard", "openvpn"}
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

func TestTheSignInShowsEveryProviderInTheOrderOfTheDesign(t *testing.T) {
	want := []ProviderChoice{
		{ID: "protonvpn", Name: "Proton VPN", Sign: signFile},
		{ID: "surfshark", Name: "Surfshark", Sign: signKey},
		{ID: "nordvpn", Name: "NordVPN", Sign: signToken},
		{ID: "pia", Name: "Private Internet Access", Sign: signLogin},
		{ID: "expressvpn", Name: "ExpressVPN", Sign: signFileLogin},
		{ID: "cyberghost", Name: "CyberGhost", Sign: signFileLogin},
		{ID: "ipvanish", Name: "IPVanish", Sign: signFile},
		{ID: "wireguard", Name: "WireGuard file", Sign: signFile},
		{ID: "openvpn", Name: "OpenVPN file", Sign: signFileLogin},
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
}

func TestAProviderIsNoLongerSoonOnceItWorks(t *testing.T) {
	got := providerChoices(map[string]Provider{"surfshark": nil, "openvpn": nil})
	want := []ProviderChoice{{ID: "surfshark", Name: "Surfshark", Sign: signKey}, {ID: "openvpn", Name: "OpenVPN file", Sign: signFileLogin}}
	if len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("got %+v", got)
	}
}

// fileProviders are those that take a WireGuard file, of a brand or not.
var fileProviders = []string{ProviderProton, ProviderIPVanish, ProviderWireGuard}

// openVPNProviders are those that take an OpenVPN file.
var openVPNProviders = []string{ProviderExpress, ProviderCyberGhost, ProviderOpenVPN}

func TestAProviderShownButThatDoesNotWorkYetIsSoon(t *testing.T) {
	got := providerChoices(map[string]Provider{ProviderNordVPN: nil})
	if len(got) != len(registry) || got[0].ID != ProviderNordVPN || got[0].Soon || slices.ContainsFunc(got[1:], func(c ProviderChoice) bool { return !c.Soon }) {
		t.Errorf("got %+v", got)
	}
}

func TestTheProvidersThatTakeAFileShareTheSameOne(t *testing.T) {
	working := newProviders(http.DefaultClient)
	var got, openVPN []string
	for _, p := range registry {
		switch working[p.id].(type) {
		case wireGuardFile:
			got = append(got, p.id)
		case openVPNFile:
			openVPN = append(openVPN, p.id)
		}
		if cfg := (Config{Provider: p.id}); cfg.asksFile() != (p.sign == signFile || p.sign == signFileLogin) || cfg.asksKey() != (p.sign == signKey) {
			t.Errorf("%s: %+v", p.id, p)
		}
	}
	if !slices.Equal(got, fileProviders) || !slices.Equal(openVPN, openVPNProviders) {
		t.Errorf("got %q and %q", got, openVPN)
	}
}

func TestAnUnknownProviderHasItsIdAsName(t *testing.T) {
	if got := (Config{Provider: "newer"}).providerName(); got != "newer" {
		t.Errorf("got %q", got)
	}
}
