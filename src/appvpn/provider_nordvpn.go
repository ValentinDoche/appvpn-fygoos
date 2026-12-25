package appvpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	nordAPI       = "https://api.nordvpn.com/v1"
	nordWireGuard = "wireguard_udp"
	nordPort      = 51820
	nordDNS       = "103.86.96.100"
	nordAddress   = "10.5.0.2/32" // the same for every NordLynx user
	countriesTTL  = 6 * time.Hour
	// Recommendations are NordVPN's own ranking of working servers. The full
	// server list also has idle servers (load 0) that never answer.
	recommendations = 10

	nordTimeout   = 20 * time.Second // per request
	nordMaxAnswer = 4 << 20          // more than any of its answers
)

// nordVPN signs in with an access token (Nord Account › NordVPN › Set up
// NordVPN manually › Access token) and uses NordLynx (WireGuard).
type nordVPN struct {
	api string
	web *http.Client

	mu        sync.Mutex // for the fields below, never held during a request
	countries []nordCountry
	fetched   time.Time
}

func newNordVPN() *nordVPN {
	return &nordVPN{api: nordAPI, web: directClient(nil, "", netip.AddrPort{})}
}

// errNoAccountKey: the token is good, but the account has no WireGuard key.
var errNoAccountKey = errors.New("no usable key for this account")

type nordCountry struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Servers int    `json:"serverCount"`
	Cities  []struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Servers int    `json:"serverCount"`
	} `json:"cities"`
}

type nordServer struct {
	Hostname     string `json:"hostname"`
	Station      string `json:"station"`
	Load         int    `json:"load"`
	Status       string `json:"status"`
	Technologies []struct {
		Identifier string `json:"identifier"`
		Metadata   []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"metadata"`
	} `json:"technologies"`
	Locations []struct {
		Country struct {
			Name string `json:"name"`
			City struct {
				Name string `json:"name"`
			} `json:"city"`
		} `json:"country"`
	} `json:"locations"`
}

func (s nordServer) publicKey() string {
	for _, t := range s.Technologies {
		if t.Identifier != nordWireGuard {
			continue
		}
		for _, m := range t.Metadata {
			if m.Name == "public_key" {
				return m.Value
			}
		}
	}
	return ""
}

func (s nordServer) place() (country, city string) {
	if len(s.Locations) == 0 {
		return "", ""
	}
	return s.Locations[0].Country.Name, s.Locations[0].Country.City.Name
}

func (n *nordVPN) get(ctx context.Context, path string, query url.Values, token string, v any) error {
	u := n.api + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	ctx, cancel := context.WithTimeout(ctx, nordTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.SetBasicAuth("token", token)
	}
	resp, body, err := fetch(n.web, req, nordMaxAnswer, time.Now)
	if err != nil {
		return fmt.Errorf("NordVPN %s: %w", path, err)
	}
	// Without a token, a 401 or 403 says nothing about the credentials.
	refused := resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden
	switch {
	case resp.StatusCode == http.StatusOK:
	case refused && token != "":
		return fmt.Errorf("NordVPN: %w", ErrBadCredentials)
	default:
		return fmt.Errorf("NordVPN %s: HTTP %d: %w", path, resp.StatusCode, ErrProviderDown)
	}
	if json.Unmarshal(body, v) != nil {
		// Not the decoder's error: it can quote the answer, which holds the key.
		return fmt.Errorf("NordVPN %s: unreadable answer: %w", path, ErrProviderDown)
	}
	return nil
}

// privateKey returns the account's NordLynx key.
func (n *nordVPN) privateKey(ctx context.Context, token string) ([]byte, error) {
	var creds struct {
		Key string `json:"nordlynx_private_key"`
	}
	if err := n.get(ctx, "/users/services/credentials", nil, token, &creds); err != nil {
		return nil, err
	}
	key, err := decodeKey(creds.Key)
	if err != nil {
		return nil, fmt.Errorf("NordVPN: %w", errNoAccountKey)
	}
	return key, nil
}

func (n *nordVPN) Verify(ctx context.Context, c Credentials) error {
	_, err := n.privateKey(ctx, c.Token)
	return err
}

func (n *nordVPN) nordCountries(ctx context.Context) ([]nordCountry, error) {
	n.mu.Lock()
	last, fetched := n.countries, n.fetched
	n.mu.Unlock()
	if len(last) > 0 && time.Since(fetched) < countriesTTL {
		return last, nil
	}
	var list []nordCountry
	if err := n.get(ctx, "/servers/countries", nil, "", &list); err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	n.mu.Lock()
	defer n.mu.Unlock()
	n.countries, n.fetched = list, time.Now()
	return list, nil
}

func (n *nordVPN) Countries(ctx context.Context) ([]Country, error) {
	list, err := n.nordCountries(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]Country, 0, len(list))
	for _, c := range list {
		cc := Country{Code: c.Code, Name: c.Name, Servers: c.Servers}
		for _, city := range c.Cities {
			cc.Cities = append(cc.Cities, City{Name: city.Name, Servers: city.Servers})
		}
		res = append(res, cc)
	}
	return res, nil
}

// servers returns NordVPN's recommended WireGuard servers, best first, in
// the location (anywhere when empty).
func (n *nordVPN) servers(ctx context.Context, loc Location) ([]nordServer, error) {
	q := url.Values{}
	q.Set("filters[servers_technologies][identifier]", nordWireGuard)
	q.Set("limit", strconv.Itoa(recommendations))
	if loc.Country != "" {
		countryID, cityID, err := n.locationIDs(ctx, loc)
		if err != nil {
			return nil, err
		}
		if cityID != 0 {
			q.Set("filters[country_city_id]", strconv.Itoa(cityID))
		} else {
			q.Set("filters[country_id]", strconv.Itoa(countryID))
		}
	}
	var list []nordServer
	err := n.get(ctx, "/servers/recommendations", q, "", &list)
	return list, err
}

// locationIDs finds NordVPN's ids for a country code and city name.
func (n *nordVPN) locationIDs(ctx context.Context, loc Location) (country, city int, err error) {
	countries, err := n.nordCountries(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, c := range countries {
		if !strings.EqualFold(c.Code, loc.Country) {
			continue
		}
		if loc.City == "" {
			return c.ID, 0, nil
		}
		for _, ci := range c.Cities {
			if strings.EqualFold(ci.Name, loc.City) {
				return c.ID, ci.ID, nil
			}
		}
		return 0, 0, fmt.Errorf("city %s: %w", loc.City, ErrNoServer)
	}
	return 0, 0, fmt.Errorf("country %s: %w", loc.Country, ErrNoServer)
}

// tunnel is the configuration for this server, false when it cannot be used:
// offline, no WireGuard key or no IPv4 address.
func (s nordServer) tunnel(key []byte) (TunnelConfig, bool) {
	if s.Status != "" && s.Status != "online" {
		return TunnelConfig{}, false
	}
	peer, err := decodeKey(s.publicKey())
	if err != nil {
		return TunnelConfig{}, false
	}
	ip, err := netip.ParseAddr(s.Station)
	if err != nil || !ip.Is4() {
		return TunnelConfig{}, false
	}
	country, city := s.place()
	return TunnelConfig{
		PrivateKey: key, PeerKey: peer,
		Endpoint: netip.AddrPortFrom(ip, nordPort),
		Address:  netip.MustParsePrefix(nordAddress),
		DNS:      netip.MustParseAddr(nordDNS),
		Server:   s.Hostname, Country: country, City: city,
	}, true
}

// Tunnels asks for the key and the recommendations once, for all candidates.
func (n *nordVPN) Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error) {
	key, err := n.privateKey(ctx, c.Token)
	if err != nil {
		return nil, err
	}
	servers, err := n.servers(ctx, loc)
	if err != nil {
		return nil, err
	}
	var list []TunnelConfig
	for _, s := range servers {
		if tc, ok := s.tunnel(key); ok {
			list = append(list, tc)
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("NordVPN: %w", ErrNoServer)
	}
	// Order before the cut: servers that did not fail may be further down.
	list = orderCandidates(list, failed)
	return list[:min(len(list), maxCandidates)], nil
}
