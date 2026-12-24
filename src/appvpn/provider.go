package appvpn

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Provider ids, as saved in the config and sent by the UI: never changed.
const (
	ProviderProton    = "protonvpn"
	ProviderSurfshark = "surfshark"
	ProviderNordVPN   = "nordvpn"
	ProviderPIA       = "pia"
	ProviderIPVanish  = "ipvanish"
	ProviderWireGuard = "wireguard"
	// These use an OpenVPN file.
	ProviderExpress    = "expressvpn"
	ProviderCyberGhost = "cyberghost"
	ProviderOpenVPN    = "openvpn"
)

// signKind is what a provider asks for at sign-in.
type signKind string

const (
	signToken signKind = "token"
	signFile  signKind = "file"  // a WireGuard file
	signKey   signKind = "key"   // a WireGuard private key
	signLogin signKind = "login" // user name and password
	// signFileLogin is an OpenVPN file, with the user name and password that it
	// needs, if any.
	signFileLogin signKind = "file_login"
)

const (
	protocolWireGuard = "WireGuard" // NordLynx too
	protocolOpenVPN   = "OpenVPN"
)

// providerInfo is a provider we know, whether it works or not: that is only
// told by newProviders.
type providerInfo struct {
	id, name  string
	sign      signKind
	protocols []string // the one that App VPN uses first
}

// registry lists the providers in the order they are shown, the ones that work
// first (see providerChoices). Never changed.
var registry = [...]providerInfo{
	{id: ProviderProton, name: "Proton VPN", sign: signFile, protocols: []string{protocolWireGuard, protocolOpenVPN}},
	{id: ProviderSurfshark, name: "Surfshark", sign: signKey, protocols: []string{protocolWireGuard, protocolOpenVPN}},
	{id: ProviderNordVPN, name: "NordVPN", sign: signToken, protocols: []string{protocolWireGuard, protocolOpenVPN}},
	{id: ProviderPIA, name: "Private Internet Access", sign: signLogin, protocols: []string{protocolWireGuard, protocolOpenVPN}},
	{id: ProviderExpress, name: "ExpressVPN", sign: signFileLogin, protocols: []string{protocolOpenVPN}},
	{id: ProviderCyberGhost, name: "CyberGhost", sign: signFileLogin, protocols: []string{protocolOpenVPN}},
	{id: ProviderIPVanish, name: "IPVanish", sign: signFile, protocols: []string{protocolWireGuard, protocolOpenVPN}},
	{id: ProviderWireGuard, name: "WireGuard file", sign: signFile, protocols: []string{protocolWireGuard}},
	{id: ProviderOpenVPN, name: "OpenVPN file", sign: signFileLogin, protocols: []string{protocolOpenVPN}},
}

// newProviders returns the providers that work, by id.
func newProviders(client *http.Client) map[string]Provider {
	file := wireGuardFile{resolver: net.DefaultResolver}
	openVPN := openVPNFile{resolver: net.DefaultResolver}
	return map[string]Provider{
		ProviderProton:    file,
		ProviderSurfshark: newSurfshark(),
		ProviderNordVPN:   newNordVPN(client),
		ProviderPIA:       newPIA(),
		ProviderIPVanish:  file,
		ProviderWireGuard: file,

		ProviderExpress:    openVPN,
		ProviderCyberGhost: openVPN,
		ProviderOpenVPN:    openVPN,
	}
}

// findProvider returns what we know of a provider. One we don't know (saved by
// a newer version) has its id as name.
func findProvider(id string) providerInfo {
	for _, p := range registry {
		if p.id == id {
			return p
		}
	}
	return providerInfo{id: id, name: id}
}

// ProviderChoice is a provider on the sign-in page.
type ProviderChoice struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Sign signKind `json:"sign"`           // token, file, key, login or file_login
	Soon bool     `json:"soon,omitempty"` // shown, but a sign-in is refused
}

// providerChoices lists the providers to show: the working ones first.
func providerChoices(working map[string]Provider) []ProviderChoice {
	var res, soon []ProviderChoice
	for _, p := range registry {
		c := ProviderChoice{ID: p.id, Name: p.name, Sign: p.sign}
		if _, ok := working[p.id]; ok {
			res = append(res, c)
		} else {
			c.Soon = true
			soon = append(soon, c)
		}
	}
	return append(res, soon...)
}

// Classes of the errors of a provider: the ones it returns wrap them.
var (
	// ErrBadCredentials: only the user can change that, the next attempts are rare.
	ErrBadCredentials = errors.New("the provider refused these credentials")
	// ErrProviderDown: no answer, or one that can't be used.
	ErrProviderDown = errors.New("cannot reach the provider")
	// ErrRateLimited: too many requests. See retryAfter for the delay it asks for.
	ErrRateLimited = errors.New("the provider asks to slow down")
	// ErrNoServer: the provider answered, but has no server for this location.
	ErrNoServer = errors.New("no server available there")
	// ErrUnknownProvider: this version can't use it. The settings may come from a
	// newer one.
	ErrUnknownProvider = errors.New("this provider is not supported yet")
	// ErrInvalidWireGuard: the WireGuard file of the user can't be used.
	ErrInvalidWireGuard = errors.New("invalid WireGuard configuration")
	errBadRequest       = errors.New("bad request") // not something our page sends
)

// Credentials are what the user gives at sign-in: a token, a user name and a
// password, a private key, or a file. They are saved as fields of Config. Strings only, they
// are compared; a new field also goes into secrets and of.
type Credentials struct {
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Key      string `json:"key,omitempty"` // WireGuard private key
	Conf     string `json:"conf,omitempty"`
	// ConfName is the name of the file, only to show it.
	ConfName string `json:"confName,omitempty"`
}

// secrets are the values that the diagnostics must never show.
func (c Credentials) secrets() []string {
	return append(blockLines(c.Conf), c.Token, c.Username, c.Password, c.Key, c.Conf)
}

// of keeps only what this kind of sign-in needs.
func (c Credentials) of(sign signKind) Credentials {
	switch sign {
	case signToken:
		return Credentials{Token: c.Token}
	case signLogin:
		return Credentials{Username: c.Username, Password: c.Password}
	case signKey:
		return Credentials{Key: c.Key}
	case signFile:
		return Credentials{Conf: c.Conf, ConfName: cleanFileName(c.ConfName)}
	case signFileLogin:
		return Credentials{Conf: c.Conf, ConfName: cleanFileName(c.ConfName), Username: c.Username, Password: c.Password}
	}
	c.ConfName = ""
	return c
}

// Location is the chosen country (code) and city; empty means any.
type Location struct {
	Country string
	City    string
	// ForwardsPort: without a country, only the servers that can forward a port;
	// in a country, these first.
	ForwardsPort bool
}

// TunnelConfig is everything needed to bring a tunnel up.
type TunnelConfig struct {
	// OpenVPN is nil for WireGuard. The keys are then empty, and Address, DNS and
	// MTU too until the server gave them, once connected.
	OpenVPN                           *openVPNParams
	PrivateKey, PeerKey, PresharedKey []byte
	Endpoint                          netip.AddrPort
	Address                           netip.Prefix
	DNS                               netip.Addr // resolver reached through the tunnel
	MTU                               int        // 0: defaultMTU
	Server, Country, City             string
	SharedName                        bool // several servers are called Server, see id
	// ID replaces the name in id, for servers that share both name and address.
	ID string
	// PortVia is the address that is asked for a port, through the tunnel. Invalid:
	// this server forwards none.
	PortVia netip.Addr
}

// id tells a server that failed from the others: its name, or its address when
// other servers have the same name.
func (tc TunnelConfig) id() string {
	if tc.ID != "" {
		return tc.ID
	}
	if tc.SharedName {
		return tc.Endpoint.Addr().String()
	}
	return tc.Server
}

// Country is a country where a provider has servers.
type Country struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Servers int    `json:"servers"`
	Cities  []City `json:"cities"`
	NoPort  bool   `json:"noPort,omitempty"` // no server there forwards a port
}

// City is a city of a Country.
type City struct {
	Name    string `json:"name"`
	Servers int    `json:"servers"`
	NoPort  bool   `json:"noPort,omitempty"`
}

// sortedCountries sorts the countries and their cities by name.
func sortedCountries(byCode map[string]*Country) []Country {
	res := make([]Country, 0, len(byCode))
	for _, c := range byCode {
		slices.SortFunc(c.Cities, func(a, b City) int { return strings.Compare(a.Name, b.Name) })
		res = append(res, *c)
	}
	slices.SortFunc(res, func(a, b Country) int { return strings.Compare(a.Name, b.Name) })
	return res
}

// Provider gets tunnel settings from a VPN service.
type Provider interface {
	// Verify checks the credentials, without connecting.
	Verify(ctx context.Context, c Credentials) error
	// Tunnels returns the servers to try at loc, best first: at least one, at
	// most maxCandidates. The servers whose id is in failed come last, never left out.
	Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error)
	// Countries lists the locations; nil when the provider has no choice.
	Countries(ctx context.Context) ([]Country, error)
}

// portClaim is what a provider gave to get the same port again. Secrets, sent
// back exactly as they were received.
type portClaim struct{ Payload, Signature string }

// forwardedPort is a port that the provider sends to this tunnel.
type forwardedPort struct {
	Port  uint16
	Renew time.Duration // to ask again after this
}

// portForwarder is a Provider that can forward a port of its servers.
type portForwarder interface {
	Provider
	// forwardPort asks for the port of this claim, or for a new one when it is
	// empty or refused. It returns the claim to keep, with an error too. dialer
	// opens sockets that only leave by the tunnel. usable tells whether the NAS can
	// use a new port.
	forwardPort(ctx context.Context, c Credentials, tc TunnelConfig, claim portClaim, dialer *net.Dialer, usable func(uint16) bool) (forwardedPort, portClaim, error)
}

var (
	errPortRefused  = errors.New("the provider refused to give a port")
	errPortUnusable = errors.New("no port that the NAS can use")
)

// maxCandidates is how many servers one connection attempt may try.
const maxCandidates = 3

// orderCandidates moves the failed servers last and otherwise keeps the
// provider's order. Leaving them out would leave a city with a single server
// without any.
func orderCandidates(servers []TunnelConfig, failed []string) []TunnelConfig {
	res := make([]TunnelConfig, 0, len(servers))
	var last []TunnelConfig
	for _, s := range servers {
		if slices.Contains(failed, s.id()) {
			last = append(last, s)
		} else {
			res = append(res, s)
		}
	}
	return append(res, last...)
}

// maxRetryAfter caps the delay a provider may ask for.
const maxRetryAfter = 15 * time.Minute

// rateLimitError is ErrRateLimited with the delay the provider asked for
// (0: none).
type rateLimitError struct{ after time.Duration }

func (e *rateLimitError) Error() string { return ErrRateLimited.Error() }
func (e *rateLimitError) Unwrap() error { return ErrRateLimited }

// retryAfter is the delay the provider asked for, 0 when it gave none.
func retryAfter(err error) time.Duration {
	if e, ok := errors.AsType[*rateLimitError](err); ok {
		return e.after
	}
	return 0
}

// parseRetryAfter reads a Retry-After header (seconds or a date), capped at
// maxRetryAfter. Anything unusable or in the past is 0.
func parseRetryAfter(value string, now time.Time) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
		s = min(max(s, 0), int(maxRetryAfter/time.Second)) // before the product, which could overflow
		return time.Duration(s) * time.Second
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	return min(max(t.Sub(now), 0), maxRetryAfter)
}

func decodeKey(s string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(k) != 32 {
		return nil, errBadKey
	}
	return k, nil
}
