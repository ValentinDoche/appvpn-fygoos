package appvpn

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	piaTokenURL = "https://www.privateinternetaccess.com/api/client/v2/token"
	// v7 also has servers that WireGuard alone cannot use.
	piaListURL = "https://serverlist.piaservers.net/vpninfo/servers/v6"
	piaDNS     = "10.0.0.243" // when a server gives none

	piaTokenTTL = 23 * time.Hour // PIA says 24
	piaListTTL  = 4 * time.Hour
	// piaListRetry: the list has only some of the servers, others may be in the
	// next one. When none of a list answers, it is asked again after this.
	piaListRetry = 10 * time.Minute

	// Together, with piaTries servers, less than connectTimeout.
	piaTokenTimeout   = 15 * time.Second
	piaListTimeout    = 10 * time.Second
	piaLatencyTimeout = time.Second
	piaKeyTimeout     = 5 * time.Second // per server
	piaSpareTimeout   = 2 * time.Second // the same, once a server accepted a key: it waits for the others

	// A key stays on its server for hours: few of them, and one after the other.
	piaCandidates = 2 // servers that accepted a key, per attempt
	piaTries      = 5 // servers asked, per attempt

	piaMaxList    = 4 << 20
	piaMaxAnswer  = 64 << 10
	piaMaxRegions = 1000 // the others are left out: there are about 200
	piaMaxProbes  = 100  // at once
)

// The CA of PIA's servers and the key that signs their list, both from PIA's
// own programs (pia-foss/manual-connections and pia-foss/desktop).
var (
	//go:embed pia_ca.pem
	piaCA []byte
	//go:embed pia_list_key.pem
	piaListKey []byte
)

var (
	// errLoginRefused is ErrBadCredentials for a password: tried again rarely,
	// or the provider may lock the account.
	errLoginRefused = fmt.Errorf("user name or password: %w", ErrBadCredentials)
	// errLoginMissing: nothing was asked. 0.5.0 drops them when it saves the
	// settings, see Config.
	errLoginMissing error = missingLogin{}
	// errSubscription: the password is good, the subscription has ended.
	errSubscription = errors.New("the subscription has expired")
	// errKeyRefused: the servers refuse our key, even with a new token.
	errKeyRefused = errors.New("the servers refused the key")
)

// missingLogin is an errLoginRefused that does not say that PIA refused.
type missingLogin struct{}

func (missingLogin) Error() string { return "no user name or no password" }
func (missingLogin) Unwrap() error { return errLoginRefused }

// pia signs in to Private Internet Access with a user name and a password. They
// give a token, and each server accepts a WireGuard key with that token. The
// token and the keys stay in memory.
//
// The token is in the URL of a registration: an error of the HTTP client quotes
// it, and must never be wrapped nor logged.
type pia struct {
	tokenURL, listURL string
	web               *http.Client   // for both URLs
	roots             *x509.CertPool // of the servers: PIA's own CA alone
	listKey           *rsa.PublicKey
	// Changed by the tests only.
	keyTimeout, spareTimeout time.Duration
	now                      func() time.Time
	latency                  func(context.Context, netip.AddrPort) (time.Duration, error)
	networks                 func() (ownNetworks, error)
	checkServer              func(netip.Addr) error // the address of a server in the list

	mu      sync.Mutex // for the fields below, never held during a request
	token   string
	owner   [sha256.Size]byte // the credentials that gave the token
	expires time.Time
	list    *piaList
	fetched time.Time
}

func newPIA() *pia {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(piaCA) {
		panic("pia_ca.pem is not a certificate") // embedded at build time
	}
	block, _ := pem.Decode(piaListKey)
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		panic(err) // embedded at build time
	}
	return &pia{
		tokenURL: piaTokenURL, listURL: piaListURL,
		web: piaClient(nil, "", netip.AddrPort{}), roots: roots, listKey: key.(*rsa.PublicKey),
		keyTimeout: piaKeyTimeout, spareTimeout: piaSpareTimeout, now: time.Now, latency: connectTime,
		networks: readOwnNetworks, checkServer: checkHost,
	}
}

// piaClient has no proxy and follows no redirect: the password or the token
// would go to another host. roots nil: the CAs of the system. With an address,
// it connects there and expects the certificate of name.
func piaClient(roots *x509.CertPool, name string, addr netip.AddrPort) *http.Client {
	tr := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: roots, ServerName: name, MinVersion: tls.VersionTLS12},
		DisableKeepAlives: true,
	}
	if addr.IsValid() {
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp4", addr.String())
		}
	}
	return &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// connectTime is how long a TCP connection takes.
func connectTime(ctx context.Context, addr netip.AddrPort) (time.Duration, error) {
	start := time.Now()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp4", addr.String())
	if err != nil {
		return 0, err
	}
	conn.Close()
	return time.Since(start), nil
}

// answer sends the request and returns the status and the body. Its errors have
// a fixed text.
func (p *pia) answer(client *http.Client, req *http.Request, limit int64) (*http.Response, []byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("no answer: %w", ErrProviderDown)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, nil, &rateLimitError{parseRetryAfter(resp.Header.Get("Retry-After"), p.now())}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, nil, fmt.Errorf("incomplete answer: %w", ErrProviderDown)
	}
	return resp, body, nil
}

// askToken gets a new token and keeps it. A refusal leaves the one in place.
func (p *pia) askToken(ctx context.Context, c Credentials) (string, error) {
	if c.Username == "" || c.Password == "" {
		return "", fmt.Errorf("PIA: %w", errLoginMissing)
	}
	ctx, cancel := context.WithTimeout(ctx, piaTokenTimeout)
	defer cancel()
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	if err := errors.Join(w.WriteField("username", c.Username), w.WriteField("password", c.Password), w.Close()); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, &form)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, body, err := p.answer(p.web, req, piaMaxAnswer)
	if err != nil {
		return "", fmt.Errorf("PIA token: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized: // not 403: a firewall or a filter in front of PIA answers it
		return "", fmt.Errorf("PIA: %w", errLoginRefused)
	case http.StatusPaymentRequired:
		return "", fmt.Errorf("PIA: %w", errSubscription)
	default:
		return "", fmt.Errorf("PIA token: HTTP %d: %w", resp.StatusCode, ErrProviderDown)
	}
	var got struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(body, &got) != nil || got.Token == "" {
		return "", fmt.Errorf("PIA token: unreadable answer: %w", ErrProviderDown)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil { // cancelled by a sign-out: forget may have run already
		return "", fmt.Errorf("PIA token: too late: %w", ErrProviderDown)
	}
	p.token, p.owner, p.expires = got.Token, ownerOf(c), p.now().Add(piaTokenTTL)
	return got.Token, nil
}

// ownerOf tells credentials apart without keeping the password once more.
func ownerOf(c Credentials) [sha256.Size]byte {
	return sha256.Sum256([]byte(strconv.Itoa(len(c.Username)) + ":" + c.Username + c.Password))
}

// savedToken is the token of these credentials, "" when there is none.
func (p *pia) savedToken(c Credentials) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.owner != ownerOf(c) || !p.now().Before(p.expires) {
		return ""
	}
	return p.token
}

// dropToken forgets a token that a server refused, unless it was replaced.
func (p *pia) dropToken(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token == token {
		p.token = ""
	}
}

// forget drops the token, unless it is the one of these credentials.
func (p *pia) forget(keep Credentials) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.owner != ownerOf(keep) {
		p.token, p.owner, p.expires = "", [sha256.Size]byte{}, time.Time{}
	}
}

// Verify keeps the token: the connection that follows needs no other.
func (p *pia) Verify(ctx context.Context, c Credentials) error {
	_, err := p.askToken(ctx, c)
	return err
}

type piaServer struct {
	IP string `json:"ip"`
	CN string `json:"cn"` // name in its certificate
}

// piaRegion is a place of the list. Its names follow no rule that PIA writes
// down: "France", "FR Streaming Optimized", "US Chicago", "UK London".
type piaRegion struct {
	Name    string `json:"name"`
	Country string `json:"country"` // code
	Geo     bool   `json:"geo"`     // virtual: the servers are somewhere else
	Offline bool   `json:"offline"`
	Servers struct {
		WG []piaServer `json:"wg"`
	} `json:"servers"`

	country, city string // to show, see name
}

func (r piaRegion) streaming() bool { return strings.HasSuffix(r.Name, piaStreaming) }

const (
	piaStreaming = "Streaming Optimized"
	piaVirtual   = " (virtual)" // after the name of a virtual location
)

type piaList struct {
	port    uint16 // where the servers accept keys
	regions []piaRegion
}

// piaServerName is the name of a machine: it goes into a URL and the log.
var piaServerName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?){0,9}$`)

// parsePIAList reads the list: one line of JSON, then its signature in base64.
// check refuses the addresses that are not a server's.
func parsePIAList(data []byte, key *rsa.PublicKey, check func(netip.Addr) error) (*piaList, error) {
	text, sig, _ := bytes.Cut(data, []byte("\n"))
	signature, err := base64.StdEncoding.DecodeString(string(bytes.Join(bytes.Fields(sig), nil)))
	sum := sha256.Sum256(text)
	if err != nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], signature) != nil {
		return nil, errors.New("wrong signature")
	}
	var raw struct {
		Groups struct {
			WG []struct {
				Ports []uint16 `json:"ports"`
			} `json:"wg"`
		} `json:"groups"`
		Regions []piaRegion `json:"regions"`
	}
	if json.Unmarshal(text, &raw) != nil {
		return nil, errors.New("not the expected JSON")
	}
	l := &piaList{}
	for _, g := range raw.Groups.WG {
		if len(g.Ports) > 0 && l.port == 0 {
			l.port = g.Ports[0]
		}
	}
	for _, r := range raw.Regions {
		r.Servers.WG = slices.DeleteFunc(r.Servers.WG, func(s piaServer) bool {
			ip, err := netip.ParseAddr(s.IP)
			return err != nil || !ip.Is4() || check(ip) != nil || !piaServerName.MatchString(s.CN)
		})
		if !r.Offline && r.Name != "" && r.Country != "" && len(r.Servers.WG) > 0 && len(l.regions) < piaMaxRegions {
			l.regions = append(l.regions, r)
		}
	}
	if l.port == 0 || len(l.regions) == 0 {
		return nil, errors.New("no WireGuard server")
	}
	l.name()
	return l, nil
}

// piaCountries are the countries that PIA lists by city only.
var piaCountries = map[string]string{
	"AU": "Australia", "CA": "Canada", "DE": "Germany", "ES": "Spain", "FI": "Finland", "GB": "United Kingdom",
	"IT": "Italy", "JP": "Japan", "SE": "Sweden", "US": "United States",
}

// withoutCode removes the code of the country that starts the name of a region.
func (r piaRegion) withoutCode() string {
	name := strings.TrimPrefix(r.Name, r.Country+" ")
	if r.Country == "GB" {
		name = strings.TrimPrefix(name, "UK ")
	}
	return name
}

// name gives each region the country and the city to show. A city is unique in
// its country, and empty where the country is all that is known. What is virtual
// says so: the country when all of it is, else the city.
func (l *piaList) name() {
	countries, physical := map[string]string{}, map[string]bool{}
	for code, name := range piaCountries {
		countries[code] = name
	}
	for _, r := range l.regions {
		if countries[r.Country] == "" && r.withoutCode() == r.Name && !r.streaming() {
			countries[r.Country] = r.Name
		}
		physical[r.Country] = physical[r.Country] || !r.Geo
	}
	count := map[[2]string]int{}
	for i := range l.regions {
		r := &l.regions[i]
		r.country = cmp.Or(countries[r.Country], r.Country)
		r.city = strings.TrimSpace(strings.TrimPrefix(r.withoutCode(), r.country))
		if r.city == "" && r.Geo && physical[r.Country] {
			r.city = r.Name // the country itself is not virtual
		}
		count[[2]string{r.Country, r.city}]++
	}
	for i := range l.regions {
		r := &l.regions[i]
		if r.city != "" && count[[2]string{r.Country, r.city}] > 1 {
			r.city = r.Name
		}
		switch {
		case !physical[r.Country]:
			r.country += piaVirtual
		case r.Geo:
			r.city += piaVirtual
		}
	}
}

// at returns the regions of a location. Without a city: those that are really
// in the country and not kept for streaming, when there are some. Without a
// country: never a virtual one nor one for streaming.
func (l *piaList) at(loc Location) []piaRegion {
	if loc.Country == "" {
		return l.where(func(r piaRegion) bool { return !r.Geo && !r.streaming() })
	}
	// A location that became virtual, or real, is still the one that was chosen.
	real := func(city string) string { return strings.TrimSuffix(city, piaVirtual) }
	here := func(r piaRegion) bool { return strings.EqualFold(r.Country, loc.Country) }
	if loc.City != "" {
		return l.where(func(r piaRegion) bool { return here(r) && strings.EqualFold(real(r.city), real(loc.City)) })
	}
	for _, keep := range []func(piaRegion) bool{
		func(r piaRegion) bool { return !r.Geo && !r.streaming() },
		func(r piaRegion) bool { return !r.streaming() },
		func(piaRegion) bool { return true },
	} {
		if res := l.where(func(r piaRegion) bool { return here(r) && keep(r) }); len(res) > 0 {
			return res
		}
	}
	return nil
}

func (l *piaList) where(keep func(piaRegion) bool) []piaRegion {
	var res []piaRegion
	for _, r := range l.regions {
		if keep(r) {
			res = append(res, r)
		}
	}
	return res
}

// servers returns the list, asked again every piaListTTL. The last good one
// serves while PIA does not answer.
func (p *pia) servers(ctx context.Context) (*piaList, error) {
	p.mu.Lock()
	last, fetched := p.list, p.fetched
	p.mu.Unlock()
	if last != nil && p.now().Sub(fetched) < piaListTTL {
		return last, nil
	}
	ctx, cancel := context.WithTimeout(ctx, piaListTimeout)
	defer cancel()
	list, err := p.askServers(ctx)
	if err != nil {
		if last != nil {
			return last, nil
		}
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list, p.fetched = list, p.now()
	return list, nil
}

func (p *pia) askServers(ctx context.Context) (*piaList, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.listURL, nil)
	if err != nil {
		return nil, err
	}
	resp, body, err := p.answer(p.web, req, piaMaxList)
	if err != nil {
		return nil, fmt.Errorf("PIA list: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("PIA list: HTTP %d: %w", resp.StatusCode, ErrProviderDown)
	}
	list, err := parsePIAList(body, p.listKey, p.checkServer)
	if err != nil {
		return nil, fmt.Errorf("PIA list: %w: %w", err, ErrProviderDown)
	}
	return list, nil
}

// noneAnswered has the list asked again soon, see piaListRetry.
func (p *pia) noneAnswered() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.now().Sub(p.fetched) >= piaListRetry {
		p.fetched = time.Time{}
	}
}

// Countries leaves the number of servers out: the list has only some of them.
// The regions for streaming are not cities.
func (p *pia) Countries(ctx context.Context) ([]Country, error) {
	list, err := p.servers(ctx)
	if err != nil {
		return nil, err
	}
	byCode := map[string]*Country{}
	for _, r := range list.regions {
		c := byCode[r.Country]
		if c == nil {
			c = &Country{Code: r.Country, Name: r.country}
			byCode[r.Country] = c
		}
		if r.city != "" && !r.streaming() {
			c.Cities = append(c.Cities, City{Name: r.city})
		}
	}
	res := make([]Country, 0, len(byCode))
	for _, c := range byCode {
		slices.SortFunc(c.Cities, func(a, b City) int { return strings.Compare(a.Name, b.Name) })
		res = append(res, *c)
	}
	slices.SortFunc(res, func(a, b Country) int { return strings.Compare(a.Name, b.Name) })
	return res, nil
}

// nearest sorts the regions by the time their first server takes to accept a
// connection. Those that do not answer in time go last, never left out.
func (p *pia) nearest(ctx context.Context, regions []piaRegion, port uint16) []piaRegion {
	if len(regions) < 2 {
		return regions
	}
	ctx, cancel := context.WithTimeout(ctx, piaLatencyTimeout)
	defer cancel()
	type timed struct {
		piaRegion
		took time.Duration
	}
	list := make([]timed, len(regions))
	var wg sync.WaitGroup
	slots := make(chan struct{}, piaMaxProbes)
	for i, r := range regions {
		wg.Go(func() {
			slots <- struct{}{} // never for long: they all end with ctx
			defer func() { <-slots }()
			took, err := p.latency(ctx, netip.AddrPortFrom(netip.MustParseAddr(r.Servers.WG[0].IP), port))
			if err != nil {
				took = time.Hour
			}
			list[i] = timed{r, took}
		})
	}
	wg.Wait()
	slices.SortStableFunc(list, func(a, b timed) int { return cmp.Compare(a.took, b.took) })
	res := make([]piaRegion, len(list))
	for i, t := range list {
		res[i] = t.piaRegion
	}
	return res
}

// Tunnels registers a new key on the servers one after the other, until
// piaCandidates have accepted it. A server that does not is skipped here: only
// candidates that can work may replace the tunnel in place.
func (p *pia) Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error) {
	token, renewed := p.savedToken(c), false
	if token == "" {
		var err error
		if token, err = p.askToken(ctx, c); err != nil {
			return nil, err
		}
		renewed = true
	}
	list, err := p.servers(ctx)
	if err != nil {
		return nil, err
	}
	regions := list.at(loc)
	if len(regions) == 0 {
		return nil, fmt.Errorf("PIA: %w", ErrNoServer)
	}
	var servers []TunnelConfig // the endpoint is where the server accepts keys
	for _, r := range p.nearest(ctx, regions, list.port) {
		for _, s := range r.Servers.WG {
			servers = append(servers, TunnelConfig{Server: s.CN, Country: r.country, City: r.city,
				Endpoint: netip.AddrPortFrom(netip.MustParseAddr(s.IP), list.port)})
		}
	}
	servers = orderCandidates(servers, failed)

	var res []TunnelConfig
	var refused, limited, last error
	limit := p.keyTimeout
	for _, s := range servers[:min(len(servers), piaTries)] {
		tc, err := p.register(ctx, s, token, limit)
		if errors.Is(err, errKeyRefused) && !renewed && len(res) == 0 {
			// The token may have ended sooner than expected: once, a new one.
			renewed = true
			p.dropToken(token)
			if token, err = p.askToken(ctx, c); err != nil {
				return nil, err
			}
			tc, err = p.register(ctx, s, token, limit)
		}
		switch {
		case err == nil:
			res, limit = append(res, tc), p.spareTimeout
		case errors.Is(err, errKeyRefused):
			refused = err
		case errors.Is(err, ErrRateLimited):
			limited = err
		default:
			last = err
		}
		if len(res) == piaCandidates || ctx.Err() != nil {
			break
		}
	}
	switch {
	case len(res) > 0:
		return res, nil
	case limited != nil:
		return nil, limited
	case refused != nil:
		p.dropToken(token)
		return nil, refused
	}
	p.noneAnswered()
	return nil, fmt.Errorf("no server accepts a key, the last one: %w", last)
}

// register gives a new key to a server and returns the tunnel it allows.
func (p *pia) register(ctx context.Context, s TunnelConfig, token string, limit time.Duration) (TunnelConfig, error) {
	fail := func(what string, class error) (TunnelConfig, error) {
		return TunnelConfig{}, fmt.Errorf("PIA server: %s: %w", what, class)
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return TunnelConfig{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	u := url.URL{Scheme: "https", Host: net.JoinHostPort(s.Server, strconv.Itoa(int(s.Endpoint.Port()))), Path: "/addKey",
		RawQuery: url.Values{"pt": {token}, "pubkey": {base64.StdEncoding.EncodeToString(key.PublicKey().Bytes())}}.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fail("bad name", ErrProviderDown) // the error quotes the URL
	}
	resp, body, err := p.answer(piaClient(p.roots, s.Server, s.Endpoint), req, piaMaxAnswer)
	if err != nil {
		return fail("key", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return fail("HTTP "+strconv.Itoa(resp.StatusCode), errKeyRefused)
	default:
		return fail("HTTP "+strconv.Itoa(resp.StatusCode), ErrProviderDown)
	}
	var got struct {
		Status string   `json:"status"`
		Key    string   `json:"server_key"`
		Port   uint16   `json:"server_port"`
		IP     string   `json:"peer_ip"`
		DNS    []string `json:"dns_servers"`
	}
	err = json.Unmarshal(body, &got)
	if got.Status != "" && got.Status != "OK" { // whatever the other fields are
		return fail("status", errKeyRefused)
	}
	if err != nil || got.Status == "" {
		return fail("unreadable answer", ErrProviderDown)
	}
	peer, err := decodeKey(got.Key)
	if err != nil || got.Port == 0 {
		return fail("no usable key or port", ErrProviderDown)
	}
	host, _, _ := strings.Cut(got.IP, "/")
	addr, err := netip.ParseAddr(host)
	if err != nil || !addr.Is4() || checkHost(addr) != nil {
		return fail("no usable address", ErrProviderDown)
	}
	own, err := p.networks()
	if err != nil {
		return fail("the addresses of the NAS cannot be read", ErrProviderDown)
	}
	if own.reach(addr) {
		return fail("its address for us is in a network of the NAS", ErrProviderDown)
	}
	s.PrivateKey, s.PeerKey = key.Bytes(), peer
	s.Endpoint = netip.AddrPortFrom(s.Endpoint.Addr(), got.Port)
	s.Address = netip.PrefixFrom(addr, addr.BitLen()) // alone: a wider one would route the home network into the tunnel
	for _, text := range append(got.DNS, piaDNS) {
		// The kernel delivers what goes to an address of the NAS to the NAS itself,
		// whatever the rules: a resolver there would ask by the home connection.
		if dns, err := netip.ParseAddr(text); err == nil && dns.Is4() && checkHost(dns) == nil && !own.has(dns) {
			s.DNS = dns
			return s, nil
		}
	}
	return fail("its DNS is an address of the NAS", ErrProviderDown)
}
