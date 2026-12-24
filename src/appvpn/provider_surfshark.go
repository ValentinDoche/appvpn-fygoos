package appvpn

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// The list that Surfshark's own programs read. It asks for no credentials.
	surfsharkListURL = "https://api.surfshark.com/v4/server/clusters/generic"
	surfsharkDomain  = ".surfshark.com"

	// As in Surfshark's help pages, the same for every server and every account.
	surfsharkAddress = "10.14.0.2"
	surfsharkPort    = 51820
	// surfsharkProbePort is the TCP port of their OpenVPN servers, only to measure
	// the connection time. Not confirmed: without an answer, see nearest.
	surfsharkProbePort = 1443

	surfsharkListTTL = 15 * time.Minute
	// surfsharkListRetry: while the last good list serves, a list that fails is
	// not asked, nor waited for, at each attempt.
	surfsharkListRetry = time.Minute

	// Together, less than connectTimeout.
	surfsharkListTimeout = 10 * time.Second
	// surfsharkLookupTimeout is for all the names: more than the 5 s that Go's
	// resolver waits for a silent name server before it asks the next one.
	surfsharkLookupTimeout = 9 * time.Second
	// surfsharkLookupRest is what the other names have once a place has an
	// address: a slow one does not hold the connection back.
	surfsharkLookupRest = 2 * time.Second

	surfsharkMaxList    = 1 << 20
	surfsharkMaxPlaces  = 1000 // the others are left out: there are about 140
	surfsharkMaxLookups = 20   // at once: the resolver is often the home router
)

var surfsharkDNS = []string{"162.252.172.57", "149.154.159.92"}

// keyError is ErrBadCredentials for a private key. Nothing was asked: it does
// not say that the provider refused, and never quotes the key.
type keyError struct{ reason string }

func (e *keyError) Error() string { return e.reason }
func (e *keyError) Unwrap() error { return ErrBadCredentials }

var (
	// errPrivateKeyMissing: 0.5.0 drops the key when it saves the settings.
	errPrivateKeyMissing = &keyError{"no private key"}
	errPrivateKeyInvalid = &keyError{"not a private key"}
	// errOwnNetwork has no class: neither the provider nor the location can help.
	errOwnNetwork = errors.New("the tunnel's address is in a network of the NAS")
)

// decodePrivateKey checks the form only. A key that is not clamped is valid: the
// kernel does it. Any 32 bytes can be a public key too, so one pasted by mistake
// can't be told apart, but for those of the servers (see surfshark.isServerKey).
func decodePrivateKey(text string) ([]byte, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errPrivateKeyMissing
	}
	key, err := decodeKey(text)
	if err != nil || bytes.Equal(key, make([]byte, len(key))) {
		return nil, errPrivateKeyInvalid
	}
	return key, nil
}

// surfshark uses a WireGuard private key that the user created in the Surfshark
// account, and Surfshark's public list of servers. The key is never sent: a
// server that does not know it stays silent, as one that is down.
type surfshark struct {
	listURL string
	web     *http.Client
	// Changed by the tests only.
	lookup   func(ctx context.Context, network, host string) ([]netip.Addr, error)
	latency  latencyFunc
	networks func() (ownNetworks, error)
	now      func() time.Time

	mu    sync.Mutex // for the fields below, never held during a request
	list  []surfsharkPlace
	renew time.Time // of the list
}

func newSurfshark() *surfshark {
	return &surfshark{listURL: surfsharkListURL, web: directClient(nil, "", netip.AddrPort{}),
		lookup: net.DefaultResolver.LookupNetIP, latency: connectTime, networks: readOwnNetworks, now: time.Now}
}

// Verify checks the form of the key, without any request.
func (s *surfshark) Verify(_ context.Context, c Credentials) error {
	key, err := decodePrivateKey(c.Key)
	if errors.Is(err, errPrivateKeyMissing) { // given empty, not lost
		err = errPrivateKeyInvalid
	}
	if err == nil {
		s.mu.Lock()
		list := s.list
		s.mu.Unlock()
		err = notServerKey(key, list)
	}
	if err != nil {
		return fmt.Errorf("Surfshark: %w", err)
	}
	return nil
}

// notServerKey refuses the public key of a server, pasted for the private one.
func notServerKey(key []byte, list []surfsharkPlace) error {
	if slices.ContainsFunc(list, func(p surfsharkPlace) bool { return bytes.Equal(p.key, key) }) {
		return errPrivateKeyInvalid
	}
	return nil
}

// surfsharkPlace is a city of the list: one name and one public key for all its
// servers.
type surfsharkPlace struct {
	code, host    string
	country, city string // to show, see parseSurfsharkList
	virtual       bool
	key           []byte
	addrs         []netip.Addr // see locate
}

// surfsharkEntry is a place as the list writes it.
type surfsharkEntry struct {
	Country string   `json:"country"`
	Code    string   `json:"countryCode"`
	City    string   `json:"location"`
	Host    string   `json:"connectionName"`
	Key     string   `json:"pubKey"`
	Load    float64  `json:"load"`
	Tags    []string `json:"tags"` // "virtual": the servers are somewhere else
}

// parseSurfsharkList reads the list, the least loaded places first: the order
// between those whose connection time is not known. What is virtual says so: the
// country when all of it is, else the city.
func parseSurfsharkList(data []byte) ([]surfsharkPlace, error) {
	var raw []json.RawMessage
	if json.Unmarshal(data, &raw) != nil {
		return nil, errors.New("not the expected JSON")
	}
	var entries []surfsharkEntry
	for _, r := range raw { // one by one: a bad entry does not lose the others
		var e surfsharkEntry
		if json.Unmarshal(r, &e) == nil {
			entries = append(entries, e)
		}
	}
	slices.SortStableFunc(entries, func(a, b surfsharkEntry) int { return cmp.Compare(a.Load, b.Load) })
	var list []surfsharkPlace
	physical := map[string]bool{}
	for _, e := range entries {
		p := surfsharkPlace{code: strings.ToUpper(e.Code), host: strings.ToLower(e.Host), country: strings.TrimSpace(e.Country),
			city: strings.TrimSpace(e.City), virtual: slices.Contains(e.Tags, "virtual")}
		var err error
		if p.key, err = decodePrivateKey(e.Key); err != nil || len(p.code) != 2 || p.country == "" || p.city == "" ||
			!serverName.MatchString(p.host) || !strings.HasSuffix(p.host, surfsharkDomain) || len(list) == surfsharkMaxPlaces {
			continue
		}
		list = append(list, p)
		physical[p.code] = physical[p.code] || !p.virtual
	}
	if len(list) == 0 {
		return nil, errors.New("no WireGuard server")
	}
	for i := range list {
		switch p := &list[i]; {
		case !physical[p.code]:
			p.country += virtualMark
		case p.virtual:
			p.city += virtualMark
		}
	}
	return list, nil
}

// servers returns the list, asked again every surfsharkListTTL. The last good
// one serves while Surfshark does not answer.
func (s *surfshark) servers(ctx context.Context) ([]surfsharkPlace, error) {
	s.mu.Lock()
	last, renew := s.list, s.renew
	s.mu.Unlock()
	if last != nil && s.now().Before(renew) {
		return last, nil
	}
	ctx, cancel := context.WithTimeout(ctx, surfsharkListTimeout)
	defer cancel()
	list, err := s.askServers(ctx)
	next := surfsharkListTTL
	if err != nil {
		if last == nil {
			return nil, err
		}
		list, next = last, surfsharkListRetry
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list, s.renew = list, s.now().Add(next)
	return list, nil
}

func (s *surfshark) askServers(ctx context.Context) ([]surfsharkPlace, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.listURL, nil)
	if err != nil {
		return nil, err
	}
	resp, body, err := fetch(s.web, req, surfsharkMaxList, s.now)
	if err != nil {
		return nil, fmt.Errorf("Surfshark list: %w", err)
	}
	if resp.StatusCode != http.StatusOK { // 401 or 403 too: no credentials were sent
		return nil, fmt.Errorf("Surfshark list: HTTP %d: %w", resp.StatusCode, ErrProviderDown)
	}
	list, err := parseSurfsharkList(body)
	if err != nil {
		return nil, fmt.Errorf("Surfshark list: %w: %w", err, ErrProviderDown)
	}
	return list, nil
}

// Countries leaves the number of servers out: the list has names, not servers.
func (s *surfshark) Countries(ctx context.Context) ([]Country, error) {
	list, err := s.servers(ctx)
	if err != nil {
		return nil, err
	}
	byCode := map[string]*Country{}
	for _, p := range list {
		c := byCode[p.code]
		if c == nil {
			c = &Country{Code: p.code, Name: p.country}
			byCode[p.code] = c
		}
		if city := (City{Name: p.city}); !slices.Contains(c.Cities, city) {
			c.Cities = append(c.Cities, city)
		}
	}
	return sortedCountries(byCode), nil
}

// surfsharkAt returns the places of a location: the city, else those that are
// really in the country when there are some, else every one that is not virtual.
func surfsharkAt(list []surfsharkPlace, loc Location) []surfsharkPlace {
	where := func(keep func(surfsharkPlace) bool) (res []surfsharkPlace) {
		for _, p := range list {
			if keep(p) {
				res = append(res, p)
			}
		}
		return res
	}
	if loc.Country == "" {
		return where(func(p surfsharkPlace) bool { return !p.virtual })
	}
	here := func(p surfsharkPlace) bool { return strings.EqualFold(p.code, loc.Country) }
	if loc.City != "" {
		// A city that became virtual, or real, is still the one that was chosen.
		real := func(city string) string { return strings.TrimSuffix(city, virtualMark) }
		return where(func(p surfsharkPlace) bool { return here(p) && strings.EqualFold(real(p.city), real(loc.City)) })
	}
	if res := where(func(p surfsharkPlace) bool { return here(p) && !p.virtual }); len(res) > 0 {
		return res
	}
	return where(here)
}

// locate looks the names up, all at once, and leaves out the places without an
// address that can be a server's. It ends surfsharkLookupRest after the first
// one that has some.
func (s *surfshark) locate(ctx context.Context, places []surfsharkPlace, own ownNetworks) []surfsharkPlace {
	ctx, cancel := context.WithTimeout(ctx, surfsharkLookupTimeout)
	defer cancel()
	enough := sync.OnceFunc(func() { time.AfterFunc(surfsharkLookupRest, cancel) })
	res := slices.Clone(places) // the list is shared
	eachAtOnce(places, surfsharkMaxLookups, func(i int, p surfsharkPlace) {
		found, err := s.lookup(ctx, "ip4", p.host)
		if err != nil {
			return
		}
		for _, a := range found {
			// Also a filter that answers with its own address.
			if a = a.Unmap(); a.Is4() && isPublic(a) && !own.reach(a) && !slices.Contains(res[i].addrs, a) {
				res[i].addrs = append(res[i].addrs, a)
				enough()
			}
		}
	})
	return slices.DeleteFunc(res, func(p surfsharkPlace) bool { return len(p.addrs) == 0 })
}

// Tunnels returns the nearest places of the location, one address of each, then
// their other addresses when there are not enough places.
func (s *surfshark) Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error) {
	key, err := decodePrivateKey(c.Key)
	if err != nil {
		return nil, fmt.Errorf("Surfshark: %w", err)
	}
	list, err := s.servers(ctx)
	if err != nil {
		return nil, err
	}
	if err := notServerKey(key, list); err != nil { // there was no list at the sign-in
		return nil, fmt.Errorf("Surfshark: %w", err)
	}
	places := surfsharkAt(list, loc)
	if len(places) == 0 {
		return nil, fmt.Errorf("Surfshark: %w", ErrNoServer)
	}
	own, err := s.networks()
	if err != nil {
		return nil, fmt.Errorf("Surfshark: the addresses of the NAS cannot be read: %w", err)
	}
	// The kernel delivers what goes to an address of the NAS to the NAS itself,
	// whatever the rules, and its networks are not reached by the tunnel.
	address := netip.MustParseAddr(surfsharkAddress)
	if own.reach(address) {
		return nil, fmt.Errorf("Surfshark: %w", errOwnNetwork)
	}
	var dns netip.Addr
	for _, text := range surfsharkDNS {
		if a := netip.MustParseAddr(text); !dns.IsValid() && !own.has(a) {
			dns = a
		}
	}
	if !dns.IsValid() {
		return nil, fmt.Errorf("Surfshark: its DNS: %w", errOwnNetwork)
	}
	if places = s.locate(ctx, places, own); len(places) == 0 {
		return nil, fmt.Errorf("Surfshark: no server name found: %w", ErrProviderDown)
	}
	places = nearest(ctx, places, func(p surfsharkPlace) netip.AddrPort {
		return netip.AddrPortFrom(p.addrs[0], surfsharkProbePort)
	}, s.latency)
	most := 0
	for _, p := range places {
		most = max(most, len(p.addrs))
	}
	var res []TunnelConfig
	for i := range most { // all of them: the first ones may have failed
		for _, p := range places {
			if i < len(p.addrs) {
				res = append(res, TunnelConfig{SharedName: true, PrivateKey: key, PeerKey: p.key, Endpoint: netip.AddrPortFrom(p.addrs[i], surfsharkPort),
					Address: netip.PrefixFrom(address, address.BitLen()), DNS: dns, Server: p.host, Country: p.country, City: p.city})
			}
		}
	}
	res = orderCandidates(res, failed)
	return res[:min(len(res), maxCandidates)], nil
}
