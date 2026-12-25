package appvpn

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The password must arrive as it was typed.
var piaUser = Credentials{Username: "p1234567", Password: " c4nary&+=é%20\"p1234567 "}

const piaToken = "canary/token+of=PIA" // the first one ends with 1, the next one with 2

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newTestCA(t *testing.T) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := testCA{key: key, cert: &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}}
	der, err := x509.CreateCertificate(rand.Reader, ca.cert, ca.cert, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	if ca.cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	return ca
}

func (ca testCA) pool() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)
	return pool
}

// certificate is for name, or for 127.0.0.1 without a name.
func (ca testCA) certificate(name string, until time.Time) (*tls.Certificate, error) {
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: until}
	if name == "" {
		leaf.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	} else {
		leaf.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca.cert, ca.key.Public(), ca.key)
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: ca.key}, err
}

// piaHome are the networks of the NAS, whatever those of the machine of the tests.
var piaHome = ownNetworks{netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("192.168.1.2/24"), netip.MustParsePrefix("10.0.0.242/32")}

type piaRequest struct{ server, token, key string }

// fakePIA plays the token service, the list and every server, on one address:
// the name that the client expects tells which server it is.
type fakePIA struct {
	*httptest.Server
	ca, other testCA
	signer    *rsa.PrivateKey
	addr      netip.AddrPort

	mu       sync.Mutex
	regions  []map[string]any
	ports    []int
	signed   func(list []byte) []byte       // nil: the list and its signature
	token    http.HandlerFunc               // nil: checks piaUser
	addKey   func(piaRequest) (int, string) // nil: accepts the last token
	bad      map[string]string              // servers with a wrong certificate (ca, name or date), dead or silent
	tokens   int                            // given
	asked    []string                       // paths
	keys     []piaRequest
	problems []string
	closing  chan struct{} // ends the silent servers

	forward []uint16                         // the ports to give, one after the other; the last one again
	granted int                              // of these, given
	portEnd string                           // expires_at of the payloads
	bound   []string                         // payloads accepted
	bind    func(q url.Values) (int, string) // nil: accepts what was given
}

// piaPortEnd: written again by Go, it loses its last zero.
const piaPortEnd = "2099-06-30T22:33:44.634933730Z"

// grant is the answer to getSignature: a JSON that nobody would write the same way.
func (f *fakePIA) grant(token string) string {
	port := f.forward[min(f.granted, len(f.forward)-1)]
	f.granted++
	text := fmt.Sprintf(`{ "token":"%s", "port":%d,"expires_at":"%s" , "n":%d}`, token, port, f.portEnd, f.granted)
	payload := base64.StdEncoding.EncodeToString([]byte(text))
	return fmt.Sprintf(`{"status":"OK","payload":"%s","signature":"%s"}`, payload, signPort(payload))
}

func signPort(payload string) string {
	sum := sha256.Sum256([]byte("canary" + payload))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// change does do between two requests.
func (f *fakePIA) change(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func piaPlace(name, code string, geo bool, servers ...string) map[string]any {
	wg := []map[string]string{}
	for _, s := range servers {
		wg = append(wg, map[string]string{"ip": "127.0.0.1", "cn": s})
	}
	return map[string]any{"id": strings.ToLower(name), "name": name, "country": code, "geo": geo, "offline": false, "servers": map[string]any{"wg": wg}}
}

func newFakePIA(t *testing.T) (*fakePIA, *pia) {
	t.Helper()
	signer, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePIA{ca: newTestCA(t), other: newTestCA(t), signer: signer, bad: map[string]string{}, closing: make(chan struct{}), portEnd: piaPortEnd,
		regions: []map[string]any{piaPlace("France", "FR", false, "paris1", "paris2", "paris3")}}
	f.Server = httptest.NewUnstartedServer(f)
	f.Config.ErrorLog = log.New(io.Discard, "", 0)              // refused certificates
	web, err := f.ca.certificate("", time.Now().Add(time.Hour)) // a client asks an address without a name
	if err != nil {
		t.Fatal(err)
	}
	f.TLS = &tls.Config{Certificates: []tls.Certificate{*web}, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		var bad string
		f.change(func() { bad = f.bad[h.ServerName] })
		switch bad {
		case "silent":
			<-f.closing
			return nil, errors.New("silent")
		case "ca":
			return f.other.certificate(h.ServerName, time.Now().Add(time.Hour))
		case "name":
			return f.ca.certificate("another", time.Now().Add(time.Hour))
		case "date":
			return f.ca.certificate(h.ServerName, time.Now().Add(-time.Hour))
		case "dead":
			return nil, errors.New("dead")
		}
		return f.ca.certificate(h.ServerName, time.Now().Add(time.Hour))
	}}
	f.StartTLS()
	t.Cleanup(func() {
		close(f.closing)
		f.Close()
		for _, p := range f.problems {
			t.Error(p)
		}
	})
	f.addr = netip.MustParseAddrPort(f.Listener.Addr().String())
	f.ports = []int{int(f.addr.Port())}
	p := newPIA()
	p.portPort = f.addr.Port()
	p.tokenURL, p.listURL = f.URL+"/token", f.URL+"/list"
	p.web = directClient(f.ca.pool(), "", netip.AddrPort{})
	p.roots, p.listKey = f.ca.pool(), &signer.PublicKey
	p.checkServer = func(netip.Addr) error { return nil } // all on 127.0.0.1
	p.networks = func() (ownNetworks, error) { return piaHome, nil }
	return f, p
}

func (f *fakePIA) signature(text []byte) string {
	sum := sha256.Sum256(text)
	sig, err := rsa.SignPKCS1v15(rand.Reader, f.signer, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	s := base64.StdEncoding.EncodeToString(sig)
	return s[:64] + "\n" + s[64:] // on several lines, as PIA's
}

func (f *fakePIA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, r.URL.Path)
	switch r.URL.Path {
	case "/token":
		if f.token != nil {
			f.token(w, r)
			return
		}
		if r.Method != http.MethodPost || r.URL.RawQuery != "" {
			f.problems = append(f.problems, "token: "+r.Method+" "+r.URL.String())
		}
		if r.FormValue("username") != piaUser.Username || r.FormValue("password") != piaUser.Password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.tokens++
		fmt.Fprintf(w, `{"token":"%s%d"}`, piaToken, f.tokens)
	case "/list":
		text, err := json.Marshal(map[string]any{"groups": map[string]any{"wg": []any{map[string]any{"name": "wireguard", "ports": f.ports}}}, "regions": f.regions})
		if err != nil {
			f.problems = append(f.problems, err.Error())
		}
		answer := []byte(string(text) + "\n\n" + f.signature(text) + "\n")
		if f.signed != nil {
			answer = f.signed(text)
		}
		w.Write(answer)
	case "/addKey":
		q := piaRequest{r.TLS.ServerName, r.URL.Query().Get("pt"), r.URL.Query().Get("pubkey")}
		f.keys = append(f.keys, q)
		if f.addKey != nil {
			code, body := f.addKey(q)
			w.WriteHeader(code)
			io.WriteString(w, body)
			return
		}
		if q.token != fmt.Sprintf("%s%d", piaToken, f.tokens) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, piaAccepted)
	case "/getSignature":
		if q := r.URL.Query(); q.Get("token") != fmt.Sprintf("%s%d", piaToken, f.tokens) {
			w.WriteHeader(http.StatusUnauthorized)
		} else if len(f.forward) == 0 {
			io.WriteString(w, `{"status":"ERROR","message":"not here"}`)
		} else {
			io.WriteString(w, f.grant(q.Get("token")))
		}
	case "/bindPort":
		q := r.URL.Query()
		code, body := http.StatusOK, `{"status":"OK","message":"port scheduled for add"}`
		if f.bind != nil {
			code, body = f.bind(q)
		} else if q.Get("signature") != signPort(q.Get("payload")) {
			code, body = http.StatusUnauthorized, `{"status":"ERROR","message":"bad signature"}`
		}
		if code == http.StatusOK && strings.Contains(body, `"OK"`) {
			f.bound = append(f.bound, q.Get("payload"))
		}
		w.WriteHeader(code)
		io.WriteString(w, body)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

const (
	piaAccepted = `{"status":"OK","server_key":"` + testPeer + `","server_port":1337,"server_ip":"198.51.100.9","server_vip":"10.10.0.1",` +
		`"peer_ip":"10.10.0.5","peer_pubkey":"x","dns_servers":["10.0.0.243","10.0.0.242"]}`
	piaLoginFailed = `{"status":"ERROR","message":"Login failed!"}`
)

func (f *fakePIA) count(path string) (n int) {
	f.change(func() {
		for _, a := range f.asked {
			if a == path {
				n++
			}
		}
	})
	return n
}

func (f *fakePIA) servers() (names []string) {
	f.change(func() {
		for _, k := range f.keys {
			names = append(names, k.server)
		}
	})
	return names
}

func piaTunnels(t *testing.T, p *pia, loc Location, failed ...string) []TunnelConfig {
	t.Helper()
	list, err := p.Tunnels(context.Background(), piaUser, loc, failed)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// expectNoPIASecret fails when an error tells the password, the user or a token.
func expectNoPIASecret(t *testing.T, err error) {
	t.Helper()
	for _, secret := range []string{piaUser.Password, "c4nary", piaUser.Username, "canary", "addKey?"} {
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("%q is in the error: %v", secret, err)
		}
	}
}

func TestPIARegistersANewKeyOnTwoServersWithOneToken(t *testing.T) {
	f, p := newFakePIA(t)
	if err := p.Verify(context.Background(), piaUser); err != nil {
		t.Fatal(err)
	}
	first := piaTunnels(t, p, Location{Country: "FR"})
	second := piaTunnels(t, p, Location{Country: "FR"}, "paris1")
	if !slices.Equal(serverNames(first), []string{"paris1", "paris2"}) || !slices.Equal(serverNames(second), []string{"paris2", "paris3"}) {
		t.Errorf("servers %v, then %v", serverNames(first), serverNames(second))
	}
	tc := first[0]
	if tc.Endpoint != netip.MustParseAddrPort("127.0.0.1:1337") || tc.Address.String() != "10.10.0.5/32" || tc.DNS.String() != "10.0.0.243" ||
		tc.Country != "France" || tc.City != "" || base64.StdEncoding.EncodeToString(tc.PeerKey) != testPeer || tc.PresharedKey != nil {
		t.Errorf("tunnel %+v", tc)
	}
	seen := map[string]bool{}
	for i, tc := range append(first, second...) {
		key, err := ecdh.X25519().NewPrivateKey(tc.PrivateKey)
		if err != nil {
			t.Fatal(err)
		}
		if public := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()); public != f.keys[i].key || seen[public] {
			t.Errorf("%s: the server got another key, or one used before", tc.Server)
		} else {
			seen[public] = true
		}
	}
	if f.count("/token") != 1 || f.count("/list") != 1 {
		t.Errorf("asked %v, want one token and one list", f.asked)
	}
}

func TestPIAAsksForATokenAgainOnlyWhenItIsNeeded(t *testing.T) {
	f, p := newFakePIA(t)
	now := time.Now()
	p.now = func() time.Time { return now }
	expect := func(when string, want int) {
		t.Helper()
		piaTunnels(t, p, Location{})
		if got := f.count("/token"); got != want {
			t.Errorf("%s: %d tokens asked, want %d", when, got, want)
		}
	}
	expect("first", 1)
	if err := p.Verify(context.Background(), Credentials{Username: "p1", Password: "wrong"}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("err = %v", err)
	}
	expect("after a refused sign-in to another account", 2)
	now = now.Add(piaTokenTTL - time.Minute)
	expect("before its end", 2)
	now = now.Add(2 * time.Minute)
	expect("after its end", 3)
	if p.savedToken(Credentials{Username: piaUser.Username, Password: "other"}) != "" || p.savedToken(piaUser) == "" {
		t.Error("the token is not kept for its own credentials only")
	}
}

func TestPIARenewsARefusedTokenOnce(t *testing.T) {
	for name, refusal := range map[string]struct {
		code int
		body string
	}{"HTTP 401": {401, ""}, "login failed": {200, piaLoginFailed}, "other types": {200, `{"status":"ERROR","server_port":"none"}`}} {
		f, p := newFakePIA(t)
		piaTunnels(t, p, Location{})
		f.change(func() {
			f.keys = nil
			f.addKey = func(q piaRequest) (int, string) {
				if q.token == piaToken+"2" {
					return 200, piaAccepted
				}
				return refusal.code, refusal.body
			}
		})
		piaTunnels(t, p, Location{})
		if got := f.servers(); !slices.Equal(got, []string{"paris1", "paris1", "paris2"}) || f.count("/token") != 2 {
			t.Errorf("%s: servers %v, %d tokens", name, got, f.count("/token"))
		}

		// Refused with a new token too: not again and again.
		f.change(func() {
			f.keys, f.asked = nil, nil
			f.addKey = func(piaRequest) (int, string) { return refusal.code, refusal.body }
		})
		_, err := p.Tunnels(context.Background(), piaUser, Location{}, nil)
		if !errors.Is(err, errKeyRefused) || errors.Is(err, ErrBadCredentials) || f.count("/token") != 1 || len(f.keys) != 4 {
			t.Errorf("%s: err %v, asked %v", name, err, f.asked)
		}
		expectNoPIASecret(t, err)
	}
}

func TestPIADropsATokenThatNoServerAccepts(t *testing.T) {
	for name, c := range map[string]struct {
		code int
		want error
		kept bool
	}{
		"refused":           {401, errKeyRefused, false},
		"too many requests": {429, ErrRateLimited, true}, // it says nothing of the token
	} {
		f, p := newFakePIA(t)
		f.addKey = func(piaRequest) (int, string) { return c.code, "" }
		if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
		if kept := p.savedToken(piaUser) != ""; kept != c.kept || f.count("/token") != 1 {
			t.Errorf("%s: token kept %t, want %t; %d asked", name, kept, c.kept, f.count("/token"))
		}
	}
}

func TestPIATellsTheRefusalsOfTheTokenServiceApart(t *testing.T) {
	classes := []error{ErrBadCredentials, errSubscription, ErrRateLimited, ErrProviderDown, ErrNoServer, errKeyRefused}
	for _, c := range []struct {
		code int
		body string
		want error
	}{
		{401, "", ErrBadCredentials}, {403, "", ErrProviderDown}, {402, "", errSubscription}, {429, "", ErrRateLimited},
		{500, "", ErrProviderDown}, {404, "", ErrProviderDown}, {200, "<html>" + piaUser.Password, ErrProviderDown},
		{200, `{"token":""}`, ErrProviderDown}, {200, `{}`, ErrProviderDown},
	} {
		f, p := newFakePIA(t)
		f.token = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "90")
			w.WriteHeader(c.code)
			io.WriteString(w, c.body)
		}
		err := p.Verify(context.Background(), piaUser)
		_, again := p.Tunnels(context.Background(), piaUser, Location{}, nil)
		for _, class := range classes {
			if errors.Is(err, class) != errors.Is(c.want, class) || errors.Is(again, class) != errors.Is(c.want, class) {
				t.Errorf("HTTP %d %s: %v, %v, want only %v", c.code, c.body, err, again, c.want)
			}
		}
		if c.code == 429 && retryAfter(err) != 90*time.Second {
			t.Errorf("delay %s", retryAfter(err))
		}
		expectNoPIASecret(t, err)
		if f.count("/list") != 0 {
			t.Error("the list was asked without a token")
		}
	}
}

func TestPIASendsNothingWithoutAUserNameOrAPassword(t *testing.T) {
	f, p := newFakePIA(t)
	for _, c := range []Credentials{{}, {Username: "p1"}, {Password: "x"}, {Token: "x"}} {
		_, err := p.Tunnels(context.Background(), c, Location{}, nil)
		for _, err := range []error{err, p.Verify(context.Background(), c)} {
			if !errors.Is(err, errLoginMissing) || !errors.Is(err, errLoginRefused) || strings.Contains(err.Error(), "refused") {
				t.Errorf("err = %v", err)
			}
			if wait := new(backoff).next(err); wait != refusedLoginDelay {
				t.Errorf("next try in %s", wait)
			}
		}
	}
	if len(f.asked) != 0 {
		t.Errorf("asked %v", f.asked)
	}
}

func TestPIAFollowsNoRedirectAndUsesNoProxy(t *testing.T) {
	reached := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer elsewhere.Close()
	f, p := newFakePIA(t)
	f.token = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}
	if err := p.Verify(context.Background(), piaUser); !errors.Is(err, ErrProviderDown) {
		t.Errorf("err = %v", err)
	}
	server := directClient(f.ca.pool(), "paris1", f.addr)
	resp, err := server.Get("https://paris1/unknown")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("server: %v, %v", resp, err)
	}
	resp.Body.Close()
	for name, c := range map[string]*http.Client{"web": newPIA().web, "server": server} {
		// Not errors.Is: the HTTP client compares with ==, so an error that only wraps this
		// one would not do.
		if c.Transport.(*http.Transport).Proxy != nil || c.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Errorf("%s: a proxy, or redirects", name)
		}
	}
	if reached {
		t.Error("the redirect was followed")
	}
}

func TestPIANeverGivesTheTokenToAServerWithoutItsCertificate(t *testing.T) {
	for _, bad := range []string{"ca", "name", "date", "dead"} {
		f, p := newFakePIA(t)
		f.bad["paris1"] = bad
		if got := serverNames(piaTunnels(t, p, Location{})); !slices.Equal(got, []string{"paris2", "paris3"}) {
			t.Errorf("wrong %s: %v", bad, got)
		}
		if slices.Contains(f.servers(), "paris1") {
			t.Errorf("wrong %s: the server got the token", bad)
		}
		f.change(func() { f.bad["paris2"], f.bad["paris3"] = bad, bad })
		_, err := p.Tunnels(context.Background(), piaUser, Location{}, nil)
		if !errors.Is(err, ErrProviderDown) {
			t.Errorf("wrong %s everywhere: %v", bad, err)
		}
		expectNoPIASecret(t, err)
	}
}

func TestPIASkipsTheServersThatGiveNothingUsable(t *testing.T) {
	good := func(old, new string) string { return strings.Replace(piaAccepted, old, new, 1) }
	for name, answer := range map[string]string{
		"not JSON": "<html>", "empty": "{}", "bad key": good(testPeer, "abc"), "no port": good("1337", "0"),
		"loopback": good("10.10.0.5", "127.0.0.1"), "IPv6": good("10.10.0.5", "fd00::1"), "no address": good("10.10.0.5", ""),
		"port of another type": good("1337", `"1337"`), "too long": `{"pad":"` + strings.Repeat("a", 64<<10) + `",` + piaAccepted[1:],
		"the NAS's address": good("10.10.0.5", "192.168.1.2"), "home network": good("10.10.0.5", "192.168.1.77"),
		"a network behind a wide prefix": good("10.10.0.5", "192.168.1.77/32"),
	} {
		f, p := newFakePIA(t)
		f.addKey = func(q piaRequest) (int, string) {
			if q.server == "paris1" {
				return 200, answer
			}
			return 200, good("10.10.0.5", "10.10.0.6/16")
		}
		list := piaTunnels(t, p, Location{})
		if !slices.Equal(serverNames(list), []string{"paris2", "paris3"}) || list[0].Address.String() != "10.10.0.6/32" {
			t.Errorf("%s: %+v", name, list)
		}
	}
	for answer, want := range map[string]string{`[]`: piaDNS, `["fd00::1","127.0.0.1","x","10.0.0.241"]`: "10.0.0.241",
		`["192.168.1.2","10.0.0.242","192.168.1.1"]`: "192.168.1.1", `["10.10.0.5","10.0.0.241"]`: "10.0.0.241", `["192.168.1.2"]`: piaDNS} {
		f, p := newFakePIA(t)
		f.addKey = func(piaRequest) (int, string) { return 200, good(`["10.0.0.243","10.0.0.242"]`, answer) }
		if got := piaTunnels(t, p, Location{})[0].DNS.String(); got != want {
			t.Errorf("DNS %s: %s, want %s", answer, got, want)
		}
	}
}

func TestPIARefusesAServerWhoseOnlyDNSIsTheNASItself(t *testing.T) {
	f, p := newFakePIA(t)
	p.networks = func() (ownNetworks, error) {
		return append(ownNetworks{netip.MustParsePrefix(piaDNS + "/32")}, piaHome...), nil
	}
	f.addKey = func(q piaRequest) (int, string) {
		if q.server == "paris2" {
			return 200, strings.Replace(piaAccepted, `["10.0.0.243",`, `["10.0.0.241",`, 1)
		}
		return 200, piaAccepted // both are the NAS's, and so is the usual one
	}
	if list := piaTunnels(t, p, Location{}); !slices.Equal(serverNames(list), []string{"paris2"}) || list[0].DNS.String() != "10.0.0.241" {
		t.Errorf("got %+v", list)
	}
	f.change(func() { f.addKey = func(piaRequest) (int, string) { return 200, piaAccepted } })
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, errOwnNetwork) || errors.Is(err, ErrProviderDown) {
		t.Errorf("every DNS: %v", err)
	}
	p.networks = func() (ownNetworks, error) { return ownNetworks{netip.MustParsePrefix("10.10.0.1/16")}, nil }
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, errOwnNetwork) || errors.Is(err, ErrProviderDown) {
		t.Errorf("every address: %v", err)
	}
	f.change(func() {
		f.addKey = func(q piaRequest) (int, string) {
			if q.server == "paris1" {
				return 503, ""
			}
			return 200, piaAccepted
		}
	})
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrProviderDown) || errors.Is(err, errOwnNetwork) {
		t.Errorf("one server is down: %v", err)
	}
	p.networks = func() (ownNetworks, error) { return nil, errors.New("x") }
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrProviderDown) {
		t.Errorf("addresses not known: %v", err)
	}
}

func TestTheNetworksOfTheNASAreThoseOfItsInterfaces(t *testing.T) {
	own, err := newPIA().networks()
	if err != nil || !own.has(netip.MustParseAddr("127.0.0.1")) || !own.reach(netip.MustParseAddr("127.9.9.9")) || own.has(netip.MustParseAddr("127.9.9.9")) {
		t.Errorf("got %v, %v", own, err)
	}
}

func TestPIADoesNotHoldAUsableServerBackForTheOthers(t *testing.T) {
	f, p := newFakePIA(t)
	if p.spareTimeout != 2*time.Second || p.keyTimeout != 5*time.Second {
		t.Errorf("limits %s, then %s", p.keyTimeout, p.spareTimeout)
	}
	p.keyTimeout, p.spareTimeout = time.Minute, 50*time.Millisecond
	f.regions = []map[string]any{piaPlace("France", "FR", false, "s1", "s2", "s3", "s4", "s5")}
	f.bad = map[string]string{"s2": "silent", "s3": "silent", "s4": "silent", "s5": "silent"}
	start := time.Now()
	if got := serverNames(piaTunnels(t, p, Location{})); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("servers %v", got)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("held back %s", took)
	}

	// Nor for a new token: the one in use is good, a server accepted it.
	f.change(func() {
		f.bad, f.asked = nil, nil
		f.addKey = func(q piaRequest) (int, string) {
			if q.server == "s1" {
				return 200, piaAccepted
			}
			return 401, ""
		}
	})
	if got := serverNames(piaTunnels(t, p, Location{})); !slices.Equal(got, []string{"s1"}) || f.count("/token") != 0 {
		t.Errorf("servers %v, asked %v", got, f.asked)
	}
}

// roundTrip answers in place of the network.
type roundTrip func(*http.Request) (*http.Response, error)

func (r roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }

func TestPIADoesNotWaitLongForAnAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		limit time.Duration
		ask   func(*pia)
	}{
		"token": {15 * time.Second, func(p *pia) {
			if err := p.Verify(context.Background(), piaUser); !errors.Is(err, ErrProviderDown) {
				t.Errorf("token: %v", err)
			}
		}},
		"list": {10 * time.Second, func(p *pia) {
			if _, err := p.Countries(context.Background()); !errors.Is(err, ErrProviderDown) {
				t.Errorf("list: %v", err)
			}
		}},
		"connection times": {time.Second, func(p *pia) {
			r := piaRegion{}
			r.Servers.WG = []piaServer{{IP: "192.0.2.1", CN: "x"}}
			if got := p.nearest(context.Background(), slices.Repeat([]piaRegion{r}, 3*maxProbes), 1337); len(got) != 3*maxProbes {
				t.Errorf("%d regions left", len(got))
			}
		}},
	} {
		synctest.Test(t, func(t *testing.T) {
			p := newPIA()
			p.web = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
				<-req.Context().Done()
				return nil, req.Context().Err()
			})}
			p.latency = func(ctx context.Context, _ netip.AddrPort) (time.Duration, error) {
				<-ctx.Done()
				return 0, ctx.Err()
			}
			end := time.AfterFunc(time.Hour, func() { panic(name + ": no limit") })
			defer end.Stop()
			start := time.Now()
			c.ask(p)
			if took := time.Since(start); took != c.limit {
				t.Errorf("%s: gave up after %s, want %s", name, took, c.limit)
			}
		})
	}
}

func TestPIALimitsTheProbesAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPIA()
		var mu sync.Mutex
		now, most, all := 0, 0, 0
		p.latency = func(context.Context, netip.AddrPort) (time.Duration, error) {
			mu.Lock()
			now, all = now+1, all+1
			most = max(most, now)
			mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			now--
			mu.Unlock()
			return time.Millisecond, nil
		}
		r := piaRegion{}
		r.Servers.WG = []piaServer{{IP: "192.0.2.1", CN: "x"}}
		p.nearest(context.Background(), slices.Repeat([]piaRegion{r}, 3*maxProbes), 1337)
		if most != maxProbes || all != 3*maxProbes {
			t.Errorf("%d at once, %d in all", most, all)
		}
	})
}

func TestPIARefusesAnAnswerThatIsTooLong(t *testing.T) {
	f, p := newFakePIA(t)
	f.token = func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"pad":"%s","token":"x"}`, strings.Repeat("a", 64<<10))
	}
	if err := p.Verify(context.Background(), piaUser); !errors.Is(err, ErrProviderDown) {
		t.Errorf("token: %v", err)
	}
	pad := ""
	f.signed = func(text []byte) []byte {
		text = []byte(`{"pad":"` + pad + `",` + string(text[1:]))
		return []byte(string(text) + "\n\n" + f.signature(text))
	}
	if _, err := p.askServers(context.Background()); err != nil {
		t.Errorf("short list: %v", err)
	}
	f.change(func() { pad = strings.Repeat("a", 4<<20) })
	if _, err := p.askServers(context.Background()); !errors.Is(err, ErrProviderDown) {
		t.Errorf("list: %v", err)
	}
}

func TestPIARefusesAnOldVersionOfTLS(t *testing.T) {
	ca := newTestCA(t)
	cert, err := ca.certificate("paris1", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}
	srv.StartTLS()
	defer srv.Close()
	client := directClient(ca.pool(), "paris1", netip.MustParseAddrPort(srv.Listener.Addr().String()))
	if resp, err := client.Get("https://paris1/"); err == nil {
		resp.Body.Close()
		t.Error("TLS 1.1 was accepted")
	}
	for name, c := range map[string]*http.Client{"web": newPIA().web, "server": client} {
		if got := c.Transport.(*http.Transport).TLSClientConfig.MinVersion; got < tls.VersionTLS12 {
			t.Errorf("%s: minimum version %#x", name, got)
		}
	}
}

func TestPIALeavesOutTheServersOfTheListThatCannotBeOne(t *testing.T) {
	f, p := newFakePIA(t)
	p.checkServer = newPIA().checkServer // as in production
	place := func(ip, cn string) map[string]any {
		r := piaPlace(ip+cn, "FR", false)
		r["servers"] = map[string]any{"wg": []map[string]string{{"ip": ip, "cn": cn}}}
		return r
	}
	f.regions = []map[string]any{place("192.0.2.1", "Server-12197-7a"), place("192.0.2.2", "paris.example.com")}
	for _, ip := range []string{"127.0.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255", "2001:db8::1", "x"} {
		f.regions = append(f.regions, place(ip, "good"))
	}
	for _, cn := range []string{"", "a b", "a/b", "a?x=", "a@b", "a:1", "-a", "a-", "a..b", ".a", "a.", "a\nb", "é", strings.Repeat("a", 64)} {
		f.regions = append(f.regions, place("192.0.2.3", cn))
	}
	list, err := p.askServers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range list.regions {
		got = append(got, r.Servers.WG[0].CN)
	}
	if !slices.Equal(got, []string{"Server-12197-7a", "paris.example.com"}) {
		t.Errorf("kept %q", got)
	}
	f.regions = slices.Repeat([]map[string]any{place("192.0.2.1", "good")}, piaMaxRegions+1)
	if list, err := p.askServers(context.Background()); err != nil || len(list.regions) != piaMaxRegions {
		t.Errorf("a very long list: %v, %v", list, err)
	}
}

func TestPIAForgetsTheTokenOfOtherCredentials(t *testing.T) {
	_, p := newFakePIA(t)
	if err := p.Verify(context.Background(), piaUser); err != nil {
		t.Fatal(err)
	}
	if p.forget(piaUser); p.savedToken(piaUser) == "" {
		t.Error("its own credentials: forgotten")
	}
	if p.forget(Credentials{}); p.token != "" || p.owner == ownerOf(piaUser) {
		t.Error("still there")
	}

	// An answer that comes just after the sign-out.
	ctx, cancel := context.WithCancel(context.Background())
	p.web = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"token":"late"}`))}, nil
	})}
	if err := p.Verify(ctx, piaUser); err == nil || p.token != "" {
		t.Errorf("late: err %v, token %q", err, p.token)
	}
}

func TestPIAAsksFewServersAndReportsARateLimit(t *testing.T) {
	f, p := newFakePIA(t)
	f.regions = []map[string]any{piaPlace("France", "FR", false, "s1", "s2", "s3", "s4", "s5", "s6", "s7")}
	f.addKey = func(piaRequest) (int, string) { return 503, "" }
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrProviderDown) || len(f.keys) != piaTries {
		t.Errorf("err %v, %d servers asked", err, len(f.keys))
	}
	f.change(func() { f.addKey = func(piaRequest) (int, string) { return 429, "" } })
	if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrRateLimited) {
		t.Errorf("err %v", err)
	}
}

func TestPIASkipsASilentServerAndStopsWhenCancelled(t *testing.T) {
	silent, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	_, p := newFakePIA(t)
	s := TunnelConfig{Server: "paris1", Endpoint: netip.MustParseAddrPort(silent.Addr().String())}
	_, err = p.register(context.Background(), s, piaToken, 50*time.Millisecond)
	if !errors.Is(err, ErrProviderDown) {
		t.Errorf("silent: %v", err)
	}
	expectNoPIASecret(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err = p.register(ctx, s, piaToken, time.Hour); err == nil {
		t.Error("cancelled: no error")
	}
	expectNoPIASecret(t, err)
}

func TestPIARefusesAListWithoutAGoodSignature(t *testing.T) {
	f, p := newFakePIA(t)
	signed := func(text []byte) []byte { return []byte(string(text) + "\n\n" + f.signature(text)) }
	for name, answer := range map[string]func([]byte) []byte{
		"changed": func(text []byte) []byte {
			return []byte(strings.Replace(string(signed(text)), "paris1", "paris9", 1))
		},
		"no signature":      func(text []byte) []byte { return text },
		"empty signature":   func(text []byte) []byte { return append(text, "\n\n"...) },
		"not base64":        func(text []byte) []byte { return append(text, "\n\n???"...) },
		"signed, not JSON":  func([]byte) []byte { return signed([]byte("hello")) },
		"signed, no server": func([]byte) []byte { return signed([]byte(`{"groups":{"wg":[{"ports":[1337]}]},"regions":[]}`)) },
		"empty":             func([]byte) []byte { return nil },
	} {
		f.change(func() { f.signed = answer })
		if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrProviderDown) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := p.Countries(context.Background()); !errors.Is(err, ErrProviderDown) {
			t.Errorf("%s: countries: %v", name, err)
		}
	}
	if len(f.keys) != 0 {
		t.Errorf("servers asked: %v", f.keys)
	}
	f.change(func() { f.signed, f.ports = nil, nil })
	if _, err := p.Countries(context.Background()); !errors.Is(err, ErrProviderDown) {
		t.Errorf("no port: %v", err)
	}
}

func TestPIAKeepsTheLastGoodListAndAsksAgainWhenNoServerAnswers(t *testing.T) {
	f, p := newFakePIA(t)
	now := time.Now()
	p.now = func() time.Time { return now }
	piaTunnels(t, p, Location{})
	now = now.Add(piaListTTL - time.Second)
	piaTunnels(t, p, Location{})
	if f.count("/list") != 1 {
		t.Errorf("list asked %d times", f.count("/list"))
	}
	now = now.Add(time.Second)
	f.change(func() { f.signed = func([]byte) []byte { return []byte("broken") } })
	piaTunnels(t, p, Location{})
	if f.count("/list") != 2 {
		t.Errorf("list asked %d times", f.count("/list"))
	}

	f.change(func() {
		f.signed = nil
		f.bad = map[string]string{"paris1": "dead", "paris2": "dead", "paris3": "dead"}
	})
	fail := func(when string, want int) {
		t.Helper()
		if _, err := p.Tunnels(context.Background(), piaUser, Location{}, nil); !errors.Is(err, ErrProviderDown) {
			t.Errorf("%s: err = %v", when, err)
		}
		if got := f.count("/list"); got != want {
			t.Errorf("%s: list asked %d times, want %d", when, got, want)
		}
	}
	fail("refreshed", 3)
	fail("just asked", 3)
	now = now.Add(piaListRetry)
	fail("old enough", 3) // asked at the next attempt
	f.change(func() { f.regions = []map[string]any{piaPlace("France", "FR", false, "paris4")} })
	if got := serverNames(piaTunnels(t, p, Location{})); !slices.Equal(got, []string{"paris4"}) {
		t.Errorf("new list: %v", got)
	}
}

func piaTestPlaces() []map[string]any {
	offline := piaPlace("Spain", "ES", false, "off")
	offline["offline"] = true
	v6 := piaPlace("Chad", "TD", false)
	v6["servers"] = map[string]any{"wg": []map[string]string{{"ip": "2001:db8::1", "cn": "v6"}, {"ip": "127.0.0.1"}}}
	return []map[string]any{
		piaPlace("Algeria", "DZ", true, "dz"), piaPlace("FR Streaming Optimized", "FR", false, "fr-so"), piaPlace("France", "FR", false, "fr"),
		piaPlace("NL Netherlands Streaming Optimized", "NL", false, "nl-so"), piaPlace("Netherlands", "NL", false, "nl"),
		piaPlace("Australia Streaming Optimized", "AU", false, "au-so"), piaPlace("AU Sydney", "AU", false, "au"),
		piaPlace("UK London", "GB", false, "gb"), piaPlace("US Chicago", "US", false, "us-chicago"),
		piaPlace("US East Streaming Optimized", "US", false, "us-so"), piaPlace("US Alabama", "US", true, "us-alabama"),
		piaPlace("Xland", "XX", false, "xx1"), piaPlace("Twin", "XX", false, "xx2"), piaPlace("XX Twin", "XX", false, "xx3"),
		piaPlace("Mixed", "YY", true, "yy1"), piaPlace("YY Town", "YY", false, "yy2"),
		offline, v6,
	}
}

func TestPIANamesItsPlacesAndLabelsTheVirtualOnes(t *testing.T) {
	f, p := newFakePIA(t)
	f.regions = piaTestPlaces()
	list, err := p.Countries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range list {
		line := c.Code + " " + c.Name + ":"
		for _, city := range c.Cities {
			line += " " + city.Name + ","
		}
		got = append(got, line)
	}
	want := []string{"DZ Algeria (virtual):", "AU Australia: Sydney,", "FR France:",
		"YY Mixed: Mixed (virtual), Town,", "NL Netherlands:",
		"GB United Kingdom: London,", "US United States: Alabama (virtual), Chicago,", "XX Xland: Twin, XX Twin,"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPIAFindsEachPlaceItListsAndCallsItTheSame(t *testing.T) {
	f, p := newFakePIA(t)
	f.regions = piaTestPlaces()
	countries, err := p.Countries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range countries {
		for _, city := range append(c.Cities, City{}) {
			tc := piaTunnels(t, p, Location{Country: c.Code, City: city.Name})[0]
			if tc.Country != c.Name || city.Name != "" && tc.City != city.Name {
				t.Errorf("%s, %s: got %s, %s", c.Name, city.Name, tc.Country, tc.City)
			}
		}
	}
	for want, loc := range map[string]Location{
		"fr": {Country: "fr"}, "us-chicago": {Country: "US"}, "dz": {Country: "DZ"}, "yy2": {Country: "YY"},
		"us-alabama": {Country: "US", City: "Alabama"}, "gb": {Country: "GB", City: "London (virtual)"}, // before the label changed
	} {
		if got := serverNames(piaTunnels(t, p, loc)); !slices.Equal(got, []string{want}) {
			t.Errorf("%+v: %v, want %s", loc, got, want)
		}
	}
	for _, loc := range []Location{{Country: "ES"}, {Country: "TD"}, {Country: "ZZ"}, {Country: "FR", City: "Paris"}} {
		if _, err := p.Tunnels(context.Background(), piaUser, loc, nil); !errors.Is(err, ErrNoServer) {
			t.Errorf("%+v: %v", loc, err)
		}
	}
	list, err := p.servers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list.at(Location{}) {
		if r.Geo || r.streaming() {
			t.Errorf("any country: %s", r.Name)
		}
	}
}

func TestPIAPrefersTheRegionThatAnswersFirst(t *testing.T) {
	f, p := newFakePIA(t)
	f.regions = nil
	took := map[string]time.Duration{}
	for i, d := range []time.Duration{30, 10, 0, 20} { // 0: silent
		ip := fmt.Sprintf("127.0.0.%d", i+1)
		place := piaPlace(ip, fmt.Sprintf("C%d", i), false)
		place["servers"] = map[string]any{"wg": []map[string]string{{"ip": ip, "cn": "s" + ip}}}
		f.regions, took[ip] = append(f.regions, place), d
	}
	silent := false
	p.latency = func(_ context.Context, a netip.AddrPort) (time.Duration, error) {
		if d := took[a.Addr().String()]; d > 0 && !silent && a.Port() == f.addr.Port() {
			return d, nil
		}
		return 0, errors.New("silent")
	}
	order := func() (got []string) {
		list, err := p.servers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range p.nearest(context.Background(), list.at(Location{}), list.port) {
			got = append(got, r.Name[len(r.Name)-1:])
		}
		return got
	}
	if got := order(); !slices.Equal(got, []string{"2", "4", "1", "3"}) {
		t.Errorf("order %v", got)
	}
	silent = true
	if got := order(); !slices.Equal(got, []string{"1", "2", "3", "4"}) {
		t.Errorf("all silent: order %v", got)
	}
	if d, err := connectTime(context.Background(), f.addr); err != nil || d < 0 {
		t.Errorf("connection time %s, %v", d, err)
	}
}

// The fingerprints are those of the files that PIA publishes.
func TestTheEmbeddedKeysOfPIAAreTheOnesItPublishes(t *testing.T) {
	block, _ := pem.Decode(piaCA)
	ca, err := x509.ParseCertificate(block.Bytes)
	if err != nil || !ca.IsCA {
		t.Fatalf("not a CA: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	if !newPIA().roots.Equal(pool) {
		t.Error("another CA is trusted for the servers")
	}
	key, _ := pem.Decode(piaListKey)
	for want, der := range map[string][]byte{
		"1fd25658456eab3041fba77ccd398ab8124edcc1b8b2fc1d55fdf6b1bbfc9d70": block.Bytes,
		"d765bfaff4cac2a98c82f597b1a7c26ba20423000e3c551f63683b999fc7851f": key.Bytes,
	} {
		if sum := sha256.Sum256(der); hex.EncodeToString(sum[:]) != want {
			t.Errorf("got %x, want %s", sum, want)
		}
	}
}
