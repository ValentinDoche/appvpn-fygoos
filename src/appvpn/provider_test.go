package appvpn

import (
	"net/http"
	"slices"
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
		{ID: "nordvpn", Name: "NordVPN", Sign: signToken},
		{ID: "wireguard", Name: "WireGuard file", Sign: signFile},
		{ID: "protonvpn", Name: "ProtonVPN", Sign: signKey, Soon: true},
		{ID: "surfshark", Name: "Surfshark", Sign: signKey, Soon: true},
		{ID: "pia", Name: "Private Internet Access", Sign: signLogin, Soon: true},
	}
	if got := providerChoices(newProviders(http.DefaultClient)); !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestAProviderIsNoLongerSoonNorHiddenOnceItWorks(t *testing.T) {
	got := providerChoices(map[string]Provider{"surfshark": nil, "openvpn": nil})
	want := []ProviderChoice{{ID: "surfshark", Name: "Surfshark", Sign: signKey}, {ID: "openvpn", Name: "OpenVPN file", Sign: signFile}}
	if len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Errorf("got %+v", got)
	}
}

func TestAnUnknownProviderHasItsIdAsName(t *testing.T) {
	if got := (Config{Provider: "newer"}).providerName(); got != "newer" {
		t.Errorf("got %q", got)
	}
}
