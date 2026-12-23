package appvpn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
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

func serverNames(list []TunnelConfig) []string {
	var names []string
	for _, tc := range list {
		names = append(names, tc.Server)
	}
	return names
}

func TestAFailedServerGoesLastAndIsStillReturned(t *testing.T) {
	list := []TunnelConfig{{Server: "a"}, {Server: "b"}, {Server: "c"}, {Server: "d"}}
	for _, c := range []struct {
		failed []string
		want   string
	}{
		{nil, "a b c d"},
		{[]string{"a"}, "b c d a"},
		{[]string{"c", "a", "gone"}, "b d a c"},
		{[]string{"a", "b", "c", "d"}, "a b c d"},
	} {
		if got := strings.Join(serverNames(orderCandidates(list, c.failed)), " "); got != c.want {
			t.Errorf("failed %v: order %q, want %q", c.failed, got, c.want)
		}
	}
	if got := strings.Join(serverNames(list), " "); got != "a b c d" {
		t.Errorf("the given list was changed: %q", got)
	}
}

func TestNordVPNGivesTheOnlyServerOfACityAgainAfterItFailed(t *testing.T) {
	paris := Location{Country: "FR", City: "Paris"}
	n := fakeNord(t)
	list, err := n.Tunnels(context.Background(), Credentials{Token: "good"}, paris, []string{"fr1.example"})
	if err != nil || !slices.Equal(serverNames(list), []string{"fr1.example"}) {
		t.Errorf("candidates %v, err %v, want fr1 again", serverNames(list), err)
	}
	tc, err := n.Tunnel(context.Background(), Credentials{Token: "good"}, paris, "fr1.example")
	if err != nil || tc.Server != "fr1.example" {
		t.Errorf("Tunnel: server %q, err %v, want fr1 again", tc.Server, err)
	}
}

// answerWith makes n's API answer with h, and counts the requests by path.
func answerWith(t *testing.T, h http.HandlerFunc) (*nordVPN, map[string]int) {
	t.Helper()
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++ // one request at a time
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	n := newNordVPN(srv.Client())
	n.api = srv.URL
	return n, calls
}

// serverJSON is one server of the recommendations, as JSON.
func serverJSON(name, station, status, key string) string {
	return `{"hostname":"` + name + `","station":"` + station + `","status":"` + status + `",
	 "technologies":[{"identifier":"wireguard_udp","metadata":[{"name":"public_key","value":"` + key + `"}]}]}`
}

func TestNordVPNGivesSeveralCandidatesInOneRoundAndSkipsUnusableServers(t *testing.T) {
	servers := "[" + strings.Join([]string{
		serverJSON("offline", "198.51.100.1", "offline", testPeer),
		serverJSON("s1", "198.51.100.2", "online", testPeer),
		serverJSON("badkey", "198.51.100.3", "online", "abc"),
		serverJSON("badip", "nowhere", "online", testPeer),
		serverJSON("s2", "198.51.100.4", "online", testPeer),
		serverJSON("s3", "198.51.100.5", "online", testPeer),
		serverJSON("s4", "198.51.100.6", "online", testPeer),
	}, ",") + "]"
	n, calls := answerWith(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/servers/recommendations" {
			w.Write([]byte(servers))
			return
		}
		w.Write([]byte(`{"nordlynx_private_key":"` + testKey + `"}`))
	})
	list, err := n.Tunnels(context.Background(), Credentials{Token: "good"}, Location{}, nil)
	if err != nil || !slices.Equal(serverNames(list), []string{"s1", "s2", "s3"}) {
		t.Fatalf("candidates %v, err %v, want s1 s2 s3", serverNames(list), err)
	}
	if calls["/users/services/credentials"] != 1 || calls["/servers/recommendations"] != 1 || len(calls) != 2 {
		t.Errorf("requests = %v, want one for the key and one for the servers", calls)
	}
	// A server that did not fail is found below the cut.
	list, err = n.Tunnels(context.Background(), Credentials{Token: "good"}, Location{}, []string{"s1", "s2", "s3"})
	if err != nil || !slices.Equal(serverNames(list), []string{"s4", "s1", "s2"}) {
		t.Errorf("candidates %v, err %v, want s4 s1 s2", serverNames(list), err)
	}
}

func TestNordVPNReportsNoServerWhenAllAreOffline(t *testing.T) {
	n, _ := answerWith(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/servers/recommendations" {
			w.Write([]byte("[" + serverJSON("off", "198.51.100.1", "offline", testPeer) + "]"))
			return
		}
		w.Write([]byte(`{"nordlynx_private_key":"` + testKey + `"}`))
	})
	if _, err := n.Tunnels(context.Background(), Credentials{Token: "good"}, Location{}, nil); !errors.Is(err, ErrNoServer) {
		t.Errorf("err = %v, want ErrNoServer", err)
	}
}

func TestNordVPNTellsRefusedCredentialsFromARateLimitAndAnUnreachableProvider(t *testing.T) {
	classes := []error{ErrBadCredentials, ErrRateLimited, ErrProviderDown, ErrNoServer}
	for status, want := range map[int]error{
		http.StatusUnauthorized:        ErrBadCredentials,
		http.StatusForbidden:           ErrBadCredentials,
		http.StatusTooManyRequests:     ErrRateLimited,
		http.StatusInternalServerError: ErrProviderDown,
		http.StatusServiceUnavailable:  ErrProviderDown,
	} {
		n, _ := answerWith(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		_, err := n.Tunnels(context.Background(), Credentials{Token: "s3cret"}, Location{}, nil)
		for _, class := range classes {
			if errors.Is(err, class) != (class == want) {
				t.Errorf("HTTP %d: err = %v, want only %v", status, err, want)
			}
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("HTTP %d: the error holds the token", status)
		}
	}
}

func TestNordVPNReportsAnUnreachableProvider(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	n := newNordVPN(srv.Client())
	n.api = srv.URL
	srv.Close()
	if err := n.Verify(context.Background(), Credentials{Token: "good"}); !errors.Is(err, ErrProviderDown) {
		t.Errorf("err = %v, want ErrProviderDown", err)
	}
}

func TestNordVPNDoesNotBlameTheCredentialsForARefusedServerList(t *testing.T) {
	n, _ := answerWith(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/servers/recommendations" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"nordlynx_private_key":"` + testKey + `"}`))
	})
	_, err := n.Tunnels(context.Background(), Credentials{Token: "good"}, Location{}, nil)
	if !errors.Is(err, ErrProviderDown) || errors.Is(err, ErrBadCredentials) {
		t.Errorf("err = %v, want ErrProviderDown", err)
	}
}

func TestNordVPNReportsAnUnreadableAnswerAsAProviderFailure(t *testing.T) {
	n, _ := answerWith(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) })
	if err := n.Verify(context.Background(), Credentials{Token: "good"}); !errors.Is(err, ErrProviderDown) {
		t.Errorf("err = %v, want ErrProviderDown", err)
	}
}

func TestNordVPNCarriesTheDelayOfARateLimit(t *testing.T) {
	for header, want := range map[string]time.Duration{
		"": 0, "120": 2 * time.Minute, "86400": maxRetryAfter,
	} {
		n, _ := answerWith(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", header)
			w.WriteHeader(http.StatusTooManyRequests)
		})
		err := n.Verify(context.Background(), Credentials{Token: "good"})
		if !errors.Is(err, ErrRateLimited) || retryAfter(err) != want {
			t.Errorf("Retry-After %q: err %v, delay %s, want %s", header, err, retryAfter(err), want)
		}
	}
}

func TestARetryAfterIsReadAsSecondsOrADateAndCapped(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for value, want := range map[string]time.Duration{
		"90":                  90 * time.Second,
		" 90 ":                90 * time.Second,
		"0":                   0,
		"-5":                  0,
		"soon":                0,
		"9223372036854775807": maxRetryAfter,
		now.Add(time.Minute).Format(http.TimeFormat):    time.Minute,
		now.Add(-time.Minute).Format(http.TimeFormat):   0,
		now.Add(48 * time.Hour).Format(http.TimeFormat): maxRetryAfter,
	} {
		if got := parseRetryAfter(value, now); got != want {
			t.Errorf("%q: %s, want %s", value, got, want)
		}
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
