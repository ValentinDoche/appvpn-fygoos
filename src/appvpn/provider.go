package appvpn

import (
	"context"
	"encoding/base64"
	"errors"
	"net/netip"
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
	// Tunnel picks a server at loc, never avoid (a server that just failed).
	Tunnel(ctx context.Context, c Credentials, loc Location, avoid string) (TunnelConfig, error)
	// Countries lists the locations; nil when the provider has no choice.
	Countries(ctx context.Context) ([]Country, error)
}

func decodeKey(s string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(k) != 32 {
		return nil, ErrInvalidWireGuard
	}
	return k, nil
}
