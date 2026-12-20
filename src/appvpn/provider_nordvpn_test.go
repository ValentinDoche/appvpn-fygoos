package appvpn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const fakeServers = `[
 {"hostname":"fr1.example","station":"198.51.100.1","load":40,"status":"online",
  "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + testPeer + `"}]}],
  "locations":[{"country":{"name":"France","city":{"name":"Paris"}}}]},
 {"hostname":"fr2.example","station":"198.51.100.2","load":10,"status":"online",
  "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + testPeer + `"}]}],
  "locations":[{"country":{"name":"France","city":{"name":"Marseille"}}}]},
 {"hostname":"fr3.example","station":"198.51.100.3","load":5,"status":"offline",
  "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + testPeer + `"}]}],
  "locations":[{"country":{"name":"France","city":{"name":"Paris"}}}]}
]`

// parisServers: the city filter's answer, an offline server first.
const parisServers = `[
 {"hostname":"fr3.example","station":"198.51.100.3","load":5,"status":"offline",
  "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + testPeer + `"}]}],
  "locations":[{"country":{"name":"France","city":{"name":"Paris"}}}]},
 {"hostname":"fr1.example","station":"198.51.100.1","load":40,"status":"online",
  "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + testPeer + `"}]}],
  "locations":[{"country":{"name":"France","city":{"name":"Paris"}}}]}
]`

func fakeNord(t *testing.T) *nordVPN {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/users/services/credentials", func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); pass != "good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"nordlynx_private_key":"` + testKey + `"}`))
	})
	mux.HandleFunc("/servers/countries", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":74,"name":"France","code":"FR","serverCount":3,"cities":[{"id":1,"name":"Paris","serverCount":2},{"id":2,"name":"Marseille","serverCount":1}]}]`))
	})
	mux.HandleFunc("/servers/recommendations", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("filters[country_city_id]") == "1":
			w.Write([]byte(parisServers))
		case q.Get("filters[country_id]") == "74", q.Get("filters[country_id]") == "" && q.Get("filters[country_city_id]") == "":
			w.Write([]byte(fakeServers))
		default:
			w.Write([]byte(`[]`))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	n := newNordVPN(srv.Client())
	n.api = srv.URL
	return n
}

func TestNordVPNTakesTheFirstOnlineRecommendationInTheCity(t *testing.T) {
	tc, err := fakeNord(t).Tunnel(context.Background(), Credentials{Token: "good"}, Location{Country: "fr", City: "paris"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if tc.Server != "fr1.example" || tc.Endpoint.String() != "198.51.100.1:51820" {
		t.Errorf("server %s %s, want fr1 (fr3 is offline)", tc.Server, tc.Endpoint)
	}
	if tc.Address.String() != nordAddress || tc.DNS.String() != nordDNS || tc.City != "Paris" {
		t.Errorf("address %s dns %s city %s", tc.Address, tc.DNS, tc.City)
	}
}

func TestNordVPNAvoidsTheServerThatJustFailed(t *testing.T) {
	tc, err := fakeNord(t).Tunnel(context.Background(), Credentials{Token: "good"}, Location{Country: "FR"}, "fr1.example")
	if err != nil {
		t.Fatal(err)
	}
	if tc.Server != "fr2.example" {
		t.Errorf("server %s, want fr2", tc.Server)
	}
}

func TestNordVPNReportsARefusedToken(t *testing.T) {
	err := fakeNord(t).Verify(context.Background(), Credentials{Token: "bad"})
	if !errors.Is(err, ErrBadCredentials) {
		t.Errorf("err = %v, want ErrBadCredentials", err)
	}
}

func TestNordVPNReportsAnUnknownCity(t *testing.T) {
	_, err := fakeNord(t).Tunnel(context.Background(), Credentials{Token: "good"}, Location{Country: "FR", City: "Lyon"}, "")
	if !errors.Is(err, ErrNoServer) {
		t.Errorf("err = %v, want ErrNoServer", err)
	}
}

func TestNordVPNReportsAnUnknownCountry(t *testing.T) {
	_, err := fakeNord(t).Tunnel(context.Background(), Credentials{Token: "good"}, Location{Country: "ZZ"}, "")
	if !errors.Is(err, ErrNoServer) {
		t.Errorf("err = %v, want ErrNoServer", err)
	}
}

func TestNordVPNListsCountriesWithCities(t *testing.T) {
	list, err := fakeNord(t).Countries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Code != "FR" || len(list[0].Cities) != 2 {
		t.Errorf("countries = %+v", list)
	}
}
