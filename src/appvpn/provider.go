package appvpn

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
	"slices"
	"strings"
)

// Provider names, as saved in the config and sent by the UI.
const (
	ProviderNordVPN   = "nordvpn"
	ProviderWireGuard = "wireguard"
)

var (
	ErrBadCredentials   = errors.New("the provider refused these credentials")
	ErrProviderDown     = errors.New("cannot reach the provider")
	ErrNoServer         = errors.New("no server available there")
	ErrUnknownProvider  = errors.New("this provider is not supported yet")
	ErrInvalidWireGuard = errors.New("invalid WireGuard configuration")
)

// Credentials are what the user gives at sign-in: a token or a file.
type Credentials struct {
	Token string
	Conf  string
}

// Location is the chosen country (code) and city; empty means any.
type Location struct {
	Country string
	City    string
}

// TunnelConfig is everything needed to bring a WireGuard tunnel up.
type TunnelConfig struct {
	PrivateKey, PeerKey, PresharedKey []byte
	Endpoint                          netip.AddrPort
	Address                           netip.Prefix
	DNS                               netip.Addr // resolver reached through the tunnel
	MTU                               int        // 0: defaultMTU
	Server, Country, City             string
}

// Country and City list where a provider has servers.
type Country struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Servers int    `json:"servers"`
	Cities  []City `json:"cities"`
}

type City struct {
	Name    string `json:"name"`
	Servers int    `json:"servers"`
}

// Provider gets tunnel settings from a VPN service.
type Provider interface {
	// Verify checks the credentials, without connecting.
	Verify(ctx context.Context, c Credentials) error
	// Tunnel is the first of Tunnels, with avoid as the only failed server.
	Tunnel(ctx context.Context, c Credentials, loc Location, avoid string) (TunnelConfig, error)
	// Countries lists the locations; nil when the provider has no choice.
	Countries(ctx context.Context) ([]Country, error)
}

// candidateProvider is a Provider that gives several servers to try in one
// request.
type candidateProvider interface {
	Provider
	// Tunnels returns the servers to try at loc, best first: at least one, at
	// most maxCandidates. The servers named in failed come last, never left out.
	Tunnels(ctx context.Context, c Credentials, loc Location, failed []string) ([]TunnelConfig, error)
}

var (
	_ candidateProvider = (*nordVPN)(nil)
	_ candidateProvider = wireGuardFile{}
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
		if slices.Contains(failed, s.Server) {
			last = append(last, s)
		} else {
			res = append(res, s)
		}
	}
	return append(res, last...)
}

// firstTunnel is the first candidate of an answer of Tunnels.
func firstTunnel(list []TunnelConfig, err error) (TunnelConfig, error) {
	if err != nil {
		return TunnelConfig{}, err
	}
	return list[0], nil
}

func decodeKey(s string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(k) != 32 {
		return nil, ErrInvalidWireGuard
	}
	return k, nil
}
