package appvpn

import (
	"context"
	"encoding/json"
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
)

// nordVPN signs in with an access token (Nord Account › NordVPN › Set up
// NordVPN manually › Access token) and uses NordLynx (WireGuard).
type nordVPN struct {
	api    string
	client *http.Client

	mu        sync.Mutex
	countries []nordCountry
	fetched   time.Time
}

func newNordVPN(client *http.Client) *nordVPN {
	return &nordVPN{api: nordAPI, client: client}
}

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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.SetBasicAuth("token", token)
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return fmt.Errorf("NordVPN: %w", ErrProviderDown)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("NordVPN: %w", ErrBadCredentials)
	default:
		return fmt.Errorf("NordVPN %s: HTTP %d: %w", path, resp.StatusCode, ErrProviderDown)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("NordVPN %s: %w", path, err)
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
	return decodeKey(creds.Key)
}

func (n *nordVPN) Verify(ctx context.Context, c Credentials) error {
	_, err := n.privateKey(ctx, c.Token)
	return err
}

func (n *nordVPN) nordCountries(ctx context.Context) ([]nordCountry, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.countries) > 0 && time.Since(n.fetched) < countriesTTL {
		return n.countries, nil
	}
	var list []nordCountry
	if err := n.get(ctx, "/servers/countries", nil, "", &list); err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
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

// pickNordServer returns the first usable server, in NordVPN's order.
func pickNordServer(list []nordServer, avoid string) (nordServer, error) {
	for _, s := range list {
		if s.Hostname == avoid || s.publicKey() == "" || (s.Status != "" && s.Status != "online") {
			continue
		}
		return s, nil
	}
	return nordServer{}, ErrNoServer
}

func (n *nordVPN) Tunnel(ctx context.Context, c Credentials, loc Location, avoid string) (TunnelConfig, error) {
	key, err := n.privateKey(ctx, c.Token)
	if err != nil {
		return TunnelConfig{}, err
	}
	list, err := n.servers(ctx, loc)
	if err != nil {
		return TunnelConfig{}, err
	}
	s, err := pickNordServer(list, avoid)
	if err != nil {
		return TunnelConfig{}, err
	}
	peer, err := decodeKey(s.publicKey())
	if err != nil {
		return TunnelConfig{}, fmt.Errorf("server %s: %w", s.Hostname, err)
	}
	ip, err := netip.ParseAddr(s.Station)
	if err != nil || !ip.Is4() {
		return TunnelConfig{}, fmt.Errorf("server %s address %q: %w", s.Hostname, s.Station, ErrNoServer)
	}
	country, city := s.place()
	return TunnelConfig{
		PrivateKey: key, PeerKey: peer,
		Endpoint: netip.AddrPortFrom(ip, nordPort),
		Address:  netip.MustParsePrefix(nordAddress),
		DNS:      netip.MustParseAddr(nordDNS),
		Server:   s.Hostname, Country: country, City: city,
	}, nil
}
