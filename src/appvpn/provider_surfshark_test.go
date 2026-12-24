package appvpn

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// surfsharkUser has a key that is not clamped: some generators write it so.
var surfsharkUser = Credentials{Key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, 32))}

// fakeSurfshark plays the public list and the resolver.
type fakeSurfshark struct {
	*httptest.Server
	mu     sync.Mutex
	places []map[string]any
	answer http.HandlerFunc        // nil: the places
	names  map[string][]netip.Addr // nil value: not found. Other names have one address
	asked  []string                // requests, whole
	looked []string
}

func (f *fakeSurfshark) change(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func (f *fakeSurfshark) requests() (n int) {
	f.change(func() { n = len(f.asked) })
	return n
}

func surfsharkKey(host string) string {
	sum := sha256.Sum256([]byte(host))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func surfsharkCity(country, code, city, host string, load int, tags ...string) map[string]any {
	return map[string]any{"country": country, "countryCode": code, "location": city, "connectionName": host + surfsharkDomain,
		"pubKey": surfsharkKey(host + surfsharkDomain), "load": load, "tags": tags, "type": "generic", "info": []any{map[string]any{"id": "x"}}}
}

func surfsharkTestPlaces() []map[string]any {
	return []map[string]any{
		surfsharkCity("Albania", "AL", "Tirana", "al-tia.prod", 1, "virtual", "p2p"),
		surfsharkCity("France", "FR", "Paris", "fr-par.prod", 9, "p2p"), surfsharkCity("France", "FR", "Marseille", "fr-mrs.prod", 5),
		surfsharkCity("France", "FR", "Bordeaux", "fr-bod.prod", 7),
		surfsharkCity("United Kingdom", "GB", "London", "uk-lon.prod", 3),
		surfsharkCity("Mixed", "YY", "Far", "yy-far.prod", 1, "virtual"), surfsharkCity("Mixed", "YY", "Here", "yy-her.prod", 20),
	}
}

// surfsharkIP is the address of a name that the test does not give.
func surfsharkIP(host string) netip.Addr {
	sum := sha256.Sum256([]byte(host))
	return netip.AddrFrom4([4]byte{203, 0, 113, sum[0]})
}

func newFakeSurfshark(t *testing.T) (*fakeSurfshark, *surfshark) {
	t.Helper()
	f := &fakeSurfshark{places: surfsharkTestPlaces(), names: map[string][]netip.Addr{}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		f.asked = append(f.asked, fmt.Sprintf("%s %s %v %s", r.Method, r.URL, r.Header, body))
		if f.answer != nil {
			f.answer(w, r)
			return
		}
		json.NewEncoder(w).Encode(f.places)
	}))
	t.Cleanup(f.Close)
	s := newSurfshark()
	s.listURL = f.URL + "/list"
	s.web.Transport.(*http.Transport).TLSClientConfig.RootCAs = f.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	s.networks = func() (ownNetworks, error) { return piaHome, nil }
	s.latency = func(context.Context, netip.AddrPort) (time.Duration, error) { return 0, errors.New("closed") }
	s.lookup = func(_ context.Context, network, host string) ([]netip.Addr, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if network != "ip4" {
			t.Errorf("%s looked up", network)
		}
		f.looked = append(f.looked, host)
		if list, ok := f.names[host]; ok {
			if list == nil {
				return nil, errors.New("not found")
			}
			return list, nil
		}
		return []netip.Addr{surfsharkIP(host)}, nil
	}
	return f, s
}

func surfsharkTunnels(t *testing.T, s *surfshark, loc Location, failed ...string) []TunnelConfig {
	t.Helper()
	list, err := s.Tunnels(context.Background(), surfsharkUser, loc, failed)
	if err != nil {
		t.Fatalf("%+v: %v", loc, err)
	}
	return list
}

// surfsharkNames are the names of the candidates, without their common end.
func surfsharkNames(list []TunnelConfig) string {
	return strings.ReplaceAll(strings.Join(serverNames(list), " "), ".prod"+surfsharkDomain, "")
}

func TestSurfsharkBuildsTheTunnelFromTheKeyAndThePublicList(t *testing.T) {
	f, s := newFakeSurfshark(t)
	f.names["uk-lon.prod.surfshark.com"] = []netip.Addr{netip.MustParseAddr("::ffff:198.51.100.7")}
	tc := surfsharkTunnels(t, s, Location{Country: "GB", City: "London"})[0]
	key, _ := base64.StdEncoding.DecodeString(surfsharkUser.Key)
	if !bytes.Equal(tc.PrivateKey, key) || base64.StdEncoding.EncodeToString(tc.PeerKey) != surfsharkKey("uk-lon.prod.surfshark.com") || tc.PresharedKey != nil ||
		tc.Endpoint.String() != "198.51.100.7:51820" || tc.Address.String() != "10.14.0.2/32" || tc.DNS.String() != "162.252.172.57" ||
		tc.Server != "uk-lon.prod.surfshark.com" || tc.Country != "United Kingdom" || tc.City != "London" || tc.MTU != 0 {
		t.Errorf("tunnel %+v", tc)
	}
	for _, r := range f.asked {
		if !strings.HasPrefix(r, "GET /list ") || strings.Contains(r, surfsharkUser.Key[:20]) {
			t.Errorf("request %s", r)
		}
	}
}

func TestSurfsharkChecksTheFormOfTheKeyWithoutAnyRequest(t *testing.T) {
	f, s := newFakeSurfshark(t)
	verify := func(key string) error { return s.Verify(context.Background(), Credentials{Key: key}) }
	private, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{surfsharkUser.Key, base64.StdEncoding.EncodeToString(private.Bytes())} {
		if err := verify(key); err != nil {
			t.Errorf("a good key: %v", err)
		}
	}
	for _, key := range []string{"", " ", "canary", surfsharkUser.Key[:43], surfsharkUser.Key[4:], "PrivateKey = " + surfsharkUser.Key,
		base64.StdEncoding.EncodeToString(make([]byte, 32)), base64.StdEncoding.EncodeToString(make([]byte, 33))} {
		err := verify(key)
		if !errors.Is(err, errPrivateKeyInvalid) || !errors.Is(err, ErrBadCredentials) || strings.Contains(err.Error(), "refused") ||
			len(key) > 2 && strings.Contains(err.Error(), key[:6]) {
			t.Errorf("%q: %v", key, err)
		}
	}
	if len(f.asked)+len(f.looked) != 0 {
		t.Errorf("asked %q, looked up %q", f.asked, f.looked)
	}

	// The public key of a server: refused at the sign-in when the list is there,
	// at the first connection otherwise.
	public := surfsharkKey("fr-par.prod.surfshark.com")
	if err := verify(public); err != nil {
		t.Errorf("without the list: %v", err)
	}
	if _, err := s.Tunnels(context.Background(), Credentials{Key: public}, Location{}, nil); !errors.Is(err, errPrivateKeyInvalid) {
		t.Errorf("connection: %v", err)
	}
	if err := verify(public); !errors.Is(err, errPrivateKeyInvalid) || f.requests() != 1 {
		t.Errorf("with the list: %v, %d requests", err, f.requests())
	}
}

func TestSurfsharkAsksNothingWithoutAUsableKey(t *testing.T) {
	f, s := newFakeSurfshark(t)
	for key, want := range map[string]error{"": errPrivateKeyMissing, "canary": errPrivateKeyInvalid} {
		_, err := s.Tunnels(context.Background(), Credentials{Key: key, Token: surfsharkUser.Key}, Location{}, nil)
		if !errors.Is(err, want) || !errors.Is(err, ErrBadCredentials) || strings.Contains(err.Error(), "canary") {
			t.Errorf("%q: %v", key, err)
		}
		if wait := new(backoff).next(err); wait != 5*time.Minute {
			t.Errorf("next try in %s", wait)
		}
	}
	if len(f.asked)+len(f.looked) != 0 {
		t.Errorf("asked %q, looked up %q", f.asked, f.looked)
	}
}

func TestSurfsharkListsItsPlacesAndLabelsTheVirtualOnes(t *testing.T) {
	f, s := newFakeSurfshark(t)
	f.places = append(f.places, f.places[1]) // twice the same city
	list, err := s.Countries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range list {
		line := c.Code + " " + c.Name + ":"
		for _, city := range c.Cities {
			line += " " + city.Name + ","
			if city.Servers != 0 {
				t.Errorf("%s: a number of servers", city.Name)
			}
		}
		if got = append(got, line); c.Servers != 0 {
			t.Errorf("%s: a number of servers", c.Name)
		}
	}
	want := []string{"AL Albania (virtual): Tirana,", "FR France: Bordeaux, Marseille, Paris,", "YY Mixed: Far (virtual), Here,", "GB United Kingdom: London,"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, c := range list { // each one leads where it says
		for _, city := range append(c.Cities, City{}) {
			tc := surfsharkTunnels(t, s, Location{Country: c.Code, City: city.Name})[0]
			if tc.Country != c.Name || city.Name != "" && tc.City != city.Name {
				t.Errorf("%s, %s: got %s, %s", c.Name, city.Name, tc.Country, tc.City)
			}
		}
	}
}

func TestSurfsharkFindsTheServersOfEachLocation(t *testing.T) {
	_, s := newFakeSurfshark(t)
	for loc, want := range map[Location]string{
		{}:              "uk-lon fr-mrs fr-bod", // never a virtual one. Nothing answers: the least loaded first
		{Country: "fr"}: "fr-mrs fr-bod fr-par", {Country: "FR", City: "paris"}: "fr-par", {Country: "AL"}: "al-tia",
		{Country: "YY"}: "yy-her", {Country: "YY", City: "Far (virtual)"}: "yy-far",
		{Country: "YY", City: "Far"}: "yy-far", {Country: "GB", City: "London (virtual)"}: "uk-lon", // the label changed since
	} {
		if got := surfsharkNames(surfsharkTunnels(t, s, loc)); got != want {
			t.Errorf("%+v: %s, want %s", loc, got, want)
		}
	}
	for _, loc := range []Location{{Country: "ZZ"}, {Country: "FR", City: "London"}} {
		if _, err := s.Tunnels(context.Background(), surfsharkUser, loc, nil); !errors.Is(err, ErrNoServer) {
			t.Errorf("%+v: %v", loc, err)
		}
	}
	if got := surfsharkNames(surfsharkTunnels(t, s, Location{Country: "FR"}, surfsharkIP("fr-mrs.prod.surfshark.com").String())); got != "fr-bod fr-par fr-mrs" {
		t.Errorf("after a failure: %s", got)
	}
	if got := surfsharkNames(surfsharkTunnels(t, s, Location{Country: "GB"}, surfsharkIP("uk-lon.prod.surfshark.com").String())); got != "uk-lon" {
		t.Errorf("the only one, after a failure: %s", got)
	}
}

func TestSurfsharkPrefersThePlaceThatAnswersFirst(t *testing.T) {
	_, s := newFakeSurfshark(t)
	took := map[netip.Addr]time.Duration{surfsharkIP("yy-her.prod.surfshark.com"): 10, surfsharkIP("fr-par.prod.surfshark.com"): 20,
		surfsharkIP("al-tia.prod.surfshark.com"): 1, surfsharkIP("yy-far.prod.surfshark.com"): 1}
	s.latency = func(_ context.Context, a netip.AddrPort) (time.Duration, error) {
		if d := took[a.Addr()]; d > 0 && a.Port() == 1443 {
			return d, nil
		}
		return 0, errors.New("closed")
	}
	for loc, want := range map[Location]string{{}: "yy-her fr-par uk-lon", {Country: "FR"}: "fr-par fr-mrs fr-bod"} {
		if got := surfsharkNames(surfsharkTunnels(t, s, loc)); got != want {
			t.Errorf("%+v: %s, want %s", loc, got, want)
		}
	}
}

func TestSurfsharkUsesTheOtherAddressesOfAPlaceWhenThereAreFewPlaces(t *testing.T) {
	f, s := newFakeSurfshark(t)
	addrs := func(list ...string) (res []netip.Addr) {
		for _, a := range list {
			res = append(res, netip.MustParseAddr(a))
		}
		return res
	}
	const paris, marseille, bordeaux = "fr-par.prod.surfshark.com", "fr-mrs.prod.surfshark.com", "fr-bod.prod.surfshark.com"
	f.names = map[string][]netip.Addr{paris: addrs("198.51.100.1", "198.51.100.2", "198.51.100.1", "198.51.100.3", "198.51.100.4"),
		marseille: addrs("198.51.100.11", "198.51.100.12"), bordeaux: nil}
	endpoints := func(loc Location, failed ...string) string {
		var got []string
		for _, tc := range surfsharkTunnels(t, s, loc, failed...) {
			got = append(got, strings.TrimSuffix(tc.Endpoint.String(), ":51820"))
		}
		return strings.Join(got, " ")
	}
	if got := endpoints(Location{Country: "FR", City: "Paris"}); got != "198.51.100.1 198.51.100.2 198.51.100.3" {
		t.Errorf("city: %s", got)
	}
	if got := endpoints(Location{Country: "FR"}); got != "198.51.100.11 198.51.100.1 198.51.100.12" {
		t.Errorf("country: %s", got)
	}
	// One that failed leaves its place to the next, beyond the third too.
	if got := endpoints(Location{Country: "FR", City: "Paris"}, "198.51.100.1", "198.51.100.2", "198.51.100.3"); got != "198.51.100.4 198.51.100.1 198.51.100.2" {
		t.Errorf("city, after 3 failures: %s", got)
	}
	if got := endpoints(Location{Country: "FR"}, "198.51.100.11"); got != "198.51.100.1 198.51.100.12 198.51.100.2" {
		t.Errorf("country, after a failure: %s", got)
	}

	// Not a server: the NAS itself, its network, a private network, a filter, IPv6.
	f.names[paris] = addrs("127.0.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255", "192.168.1.2", "192.168.1.1", "10.0.0.242", "10.9.9.9", "172.16.0.1", "192.168.77.1", "100.64.0.7", "169.254.1.1", "2001:db8::1", "::ffff:127.0.0.1")
	if got := endpoints(Location{Country: "FR"}); got != "198.51.100.11 198.51.100.12" {
		t.Errorf("addresses that can't be a server's: %s", got)
	}
	_, err := s.Tunnels(context.Background(), surfsharkUser, Location{Country: "FR", City: "Paris"}, nil)
	if !errors.Is(err, ErrProviderDown) || errors.Is(err, errServerNotFound) { // that sentence is about a file
		t.Errorf("no address: %v", err)
	}
}

func TestSurfsharkIsNotUsedWhenItsAddressesAreThoseOfTheNAS(t *testing.T) {
	_, s := newFakeSurfshark(t)
	home := func(list ...string) {
		s.networks = func() (own ownNetworks, _ error) {
			for _, p := range list {
				own = append(own, netip.MustParsePrefix(p))
			}
			return own, nil
		}
	}
	home("10.14.0.9/24")
	_, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil)
	if !errors.Is(err, errOwnNetwork) || errors.Is(err, ErrProviderDown) || errors.Is(err, ErrBadCredentials) {
		t.Errorf("home network: %v", err)
	}
	home("162.252.172.57/32")
	if dns := surfsharkTunnels(t, s, Location{})[0].DNS.String(); dns != "149.154.159.92" {
		t.Errorf("DNS %s", dns)
	}
	home("162.252.172.57/32", "149.154.159.92/32")
	if _, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil); !errors.Is(err, errOwnNetwork) {
		t.Errorf("both DNS: %v", err)
	}
	s.networks = func() (ownNetworks, error) { return nil, errors.New("x") }
	if _, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil); err == nil {
		t.Error("used without knowing the addresses of the NAS")
	}
}

func TestSurfsharkLeavesOutTheEntriesOfTheListThatCannotBeUsed(t *testing.T) {
	f, s := newFakeSurfshark(t)
	good := surfsharkCity("France", "FR", "Paris", "fr-par.prod", 1)
	with := func(field string, value any) map[string]any {
		e := surfsharkCity("Bad", "XX", "Bad", "bad.prod", 1)
		e[field] = value
		return e
	}
	noTags, noLoad := with("tags", nil), with("location", "No load")
	delete(noLoad, "load")
	f.places = []map[string]any{nil, good, noTags, noLoad, with("pubKey", nil), with("pubKey", "abc"), with("pubKey", base64.StdEncoding.EncodeToString(make([]byte, 32))),
		with("country", " "), with("location", ""), with("countryCode", ""), with("countryCode", "FRA"), with("connectionName", "surfshark.com")}
	for _, host := range []string{"", "vpn.example", "a b.surfshark.com", "a/b.surfshark.com", ".surfshark.com", "a\n.surfshark.com", "x.surfshark.com.example", "1.2.3.4"} {
		f.places = append(f.places, with("connectionName", host))
	}
	list, err := s.servers(context.Background())
	if err != nil || len(list) != 3 {
		t.Errorf("kept %+v, %v", list, err)
	}
	f.places = []map[string]any{with("load", "high"), with("tags", "virtual"), with("pubKey", 5), good, with("connectionName", []int{1})}
	if list, err := s.askServers(context.Background()); err != nil || len(list) != 1 || list[0].city != "Paris" {
		t.Errorf("entries of other types: kept %+v, %v", list, err)
	}
	f.places = slices.Repeat([]map[string]any{good}, surfsharkMaxPlaces+1)
	if list, err := s.askServers(context.Background()); err != nil || len(list) != surfsharkMaxPlaces {
		t.Errorf("a very long list: %d, %v", len(list), err)
	}
}

func TestSurfsharkWithoutAUsableListIsDownAndNeverARefusedKey(t *testing.T) {
	f, s := newFakeSurfshark(t)
	good, err := json.Marshal(surfsharkTestPlaces())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		code int
		body string
		want error
	}{
		{200, "<html>canary", ErrProviderDown}, {200, "", ErrProviderDown}, {200, "[]", ErrProviderDown}, {200, "null", ErrProviderDown},
		{200, `{"message":"canary"}`, ErrProviderDown}, {200, `[{"pubKey":"canary"}]`, ErrProviderDown}, {200, `[{"load":"canary"}]`, ErrProviderDown},
		{200, strings.Repeat(" ", surfsharkMaxList) + string(good), ErrProviderDown}, {200, string(good[:len(good)/2]), ErrProviderDown},
		{302, string(good), ErrProviderDown}, {401, "", ErrProviderDown}, {403, "", ErrProviderDown}, {404, "", ErrProviderDown}, {500, string(good), ErrProviderDown},
		{429, "", ErrRateLimited},
	} {
		f.change(func() {
			f.answer = func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "90")
				w.Header().Set("Location", "/other")
				w.WriteHeader(c.code)
				io.WriteString(w, c.body)
			}
		})
		_, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil)
		_, again := s.Countries(context.Background())
		for _, err := range []error{err, again} {
			for _, class := range []error{ErrProviderDown, ErrRateLimited, ErrBadCredentials, ErrNoServer} {
				if errors.Is(err, class) != errors.Is(c.want, class) {
					t.Errorf("HTTP %d %.30s: %v, want only %v", c.code, c.body, err, c.want)
				}
			}
			if err != nil && strings.Contains(err.Error(), "canary") {
				t.Errorf("the answer is quoted: %v", err)
			}
		}
		if c.code == 429 && retryAfter(err) != 90*time.Second {
			t.Errorf("delay %s", retryAfter(err))
		}
	}
	for _, r := range f.asked {
		if !strings.HasPrefix(r, "GET /list ") {
			t.Errorf("the redirect was followed: %s", r)
		}
	}
	f.Close()
	if _, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil); !errors.Is(err, ErrProviderDown) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("no answer: %v", err)
	}
}

func TestSurfsharkKeepsTheLastGoodList(t *testing.T) {
	f, s := newFakeSurfshark(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	expect := func(when string, want int) {
		t.Helper()
		if got := surfsharkNames(surfsharkTunnels(t, s, Location{Country: "GB"})); got != "uk-lon" || f.requests() != want {
			t.Errorf("%s: %s, list asked %d times, want %d", when, got, f.requests(), want)
		}
	}
	expect("first", 1)
	now = now.Add(15*time.Minute - time.Second)
	expect("in memory", 1)
	now = now.Add(time.Second)
	expect("too old", 2)
	f.change(func() { f.answer = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) } })
	now = now.Add(48 * time.Hour)
	expect("fails", 3)
	expect("just failed", 3)
	now = now.Add(surfsharkListRetry)
	expect("still fails", 4)
	f.change(func() {
		f.answer, f.places = nil, []map[string]any{surfsharkCity("Spain", "ES", "Madrid", "es-mad.prod", 1)}
	})
	now = now.Add(surfsharkListRetry)
	if got := surfsharkNames(surfsharkTunnels(t, s, Location{})); got != "es-mad" {
		t.Errorf("a new list: %s", got)
	}
}

func TestSurfsharkDoesNotWaitLongForAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		limit time.Duration
		ask   func(*surfshark) error
	}{
		"list": {10 * time.Second, func(s *surfshark) error {
			_, err := s.Countries(context.Background())
			return err
		}},
		"names": {9 * time.Second, func(s *surfshark) error {
			s.list, s.renew = make([]surfsharkPlace, 3*surfsharkMaxLookups), time.Now().Add(time.Hour)
			_, err := s.Tunnels(context.Background(), surfsharkUser, Location{}, nil)
			return err
		}},
	} {
		synctest.Test(t, func(t *testing.T) {
			s := newSurfshark()
			s.networks = func() (ownNetworks, error) { return nil, nil }
			s.web = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			})}
			var mu sync.Mutex
			most, now := 0, 0
			s.lookup = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
				mu.Lock()
				now++
				most = max(most, now)
				mu.Unlock()
				<-ctx.Done()
				mu.Lock()
				now--
				mu.Unlock()
				return nil, ctx.Err()
			}
			start := time.Now()
			if err := c.ask(s); !errors.Is(err, ErrProviderDown) {
				t.Errorf("%s: %v", name, err)
			}
			if took := time.Since(start); took != c.limit {
				t.Errorf("%s: gave up after %s, want %s", name, took, c.limit)
			}
			if name == "names" && most != surfsharkMaxLookups {
				t.Errorf("%d names looked up at once", most)
			}
		})
	}
}

func TestSurfsharkConnectsWhenTheFirstNameServerIsSilent(t *testing.T) {
	for name, c := range map[string]struct {
		loc  Location
		slow map[string]time.Duration // the others: at once
		took time.Duration
		want string
	}{
		// Go's resolver waits 5 s before it asks the next name server.
		"a city":       {Location{Country: "FR", City: "Paris"}, map[string]time.Duration{"fr-par": 5 * time.Second}, 5 * time.Second, "fr-par"},
		"a slow name":  {Location{}, map[string]time.Duration{"fr-mrs": time.Hour}, surfsharkLookupRest, "uk-lon fr-bod fr-par"},
		"a later name": {Location{}, map[string]time.Duration{"uk-lon": time.Second}, time.Second, "uk-lon fr-mrs fr-bod"},
	} {
		synctest.Test(t, func(t *testing.T) {
			data, err := json.Marshal(surfsharkTestPlaces())
			if err != nil {
				t.Fatal(err)
			}
			s := newSurfshark()
			if s.list, err = parseSurfsharkList(data); err != nil {
				t.Fatal(err)
			}
			s.renew = time.Now().Add(time.Hour)
			s.networks = func() (ownNetworks, error) { return nil, nil }
			s.latency = func(context.Context, netip.AddrPort) (time.Duration, error) { return 0, errors.New("closed") }
			s.lookup = func(ctx context.Context, _, host string) ([]netip.Addr, error) {
				select {
				case <-time.After(c.slow[strings.TrimSuffix(host, ".prod"+surfsharkDomain)]):
					return []netip.Addr{surfsharkIP(host)}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			start := time.Now()
			if got := surfsharkNames(surfsharkTunnels(t, s, c.loc)); got != c.want {
				t.Errorf("%s: %s, want %s", name, got, c.want)
			}
			if took := time.Since(start); took != c.took {
				t.Errorf("%s: %s, want %s", name, took, c.took)
			}
		})
	}
}

func TestSurfsharkAsksItsListDirectlyWithTheRootsOfTheSystem(t *testing.T) {
	s := newSurfshark()
	tr := s.web.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig.RootCAs != nil || tr.TLSClientConfig.InsecureSkipVerify || tr.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Errorf("transport %+v", tr)
	}
	if err := s.web.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Errorf("redirect: %v", err)
	}
	if !strings.HasPrefix(s.listURL, "https://api.surfshark.com/") {
		t.Errorf("list at %s", s.listURL)
	}
	f, fake := newFakeSurfshark(t)
	fake.web = newSurfshark().web // does not know the CA of the test
	if _, err := fake.Countries(context.Background()); !errors.Is(err, ErrProviderDown) || f.requests() != 0 {
		t.Errorf("a certificate of another CA: %v", err)
	}
}
