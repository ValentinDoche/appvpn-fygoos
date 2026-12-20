package appvpn

import (
	"context"
	"errors"
	"net"
	"testing"
)

const (
	testKey  = "YBYp8o0TqC5ftVi7qG8nRhW0LlhZ2Q6ZoMV0kG3wPk0="
	testPeer = "aGVsbG8gd29ybGQgaGVsbG8gd29ybGQgaGVsbG8gMTI="
)

const sampleConf = `[Interface]
# a comment
PrivateKey = ` + testKey + `
Address = 10.2.0.2/32, fd00::2/128
DNS = 10.2.0.1

[Peer]
PublicKey = ` + testPeer + `
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = 203.0.113.7:51820
`

func TestParseWireGuardReadsKeysAddressDNSAndEndpoint(t *testing.T) {
	tc, endpoint, err := parseWireGuard(sampleConf)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint != "203.0.113.7:51820" {
		t.Errorf("endpoint = %q", endpoint)
	}
	if tc.Address.String() != "10.2.0.2/32" {
		t.Errorf("address = %s, want the IPv4 one", tc.Address)
	}
	if tc.DNS.String() != "10.2.0.1" {
		t.Errorf("dns = %s", tc.DNS)
	}
	if len(tc.PrivateKey) != 32 || len(tc.PeerKey) != 32 || tc.PresharedKey != nil {
		t.Errorf("keys: %d %d %d", len(tc.PrivateKey), len(tc.PeerKey), len(tc.PresharedKey))
	}
}

func TestParseWireGuardFallsBackToAPublicDNS(t *testing.T) {
	conf := "[Interface]\nPrivateKey=" + testKey + "\nAddress=10.0.0.2\n[Peer]\nPublicKey=" + testPeer + "\nEndpoint=vpn.example:51820\n"
	tc, _, err := parseWireGuard(conf)
	if err != nil {
		t.Fatal(err)
	}
	if tc.DNS.String() != fallbackDNS || tc.Address.String() != "10.0.0.2/32" {
		t.Errorf("dns %s, address %s", tc.DNS, tc.Address)
	}
}

func TestParseWireGuardRejectsIncompleteFiles(t *testing.T) {
	cases := map[string]string{
		"no private key": "[Interface]\nAddress=10.0.0.2/32\n[Peer]\nPublicKey=" + testPeer + "\nEndpoint=1.2.3.4:1\n",
		"no IPv4":        "[Interface]\nPrivateKey=" + testKey + "\nAddress=fd00::2/128\n[Peer]\nPublicKey=" + testPeer + "\nEndpoint=1.2.3.4:1\n",
		"no endpoint":    "[Interface]\nPrivateKey=" + testKey + "\nAddress=10.0.0.2/32\n[Peer]\nPublicKey=" + testPeer + "\n",
		"two peers":      sampleConf + "[Peer]\nPublicKey=" + testPeer + "\n",
		"bad key":        "[Interface]\nPrivateKey=abc\n",
	}
	for name, conf := range cases {
		if _, _, err := parseWireGuard(conf); !errors.Is(err, ErrInvalidWireGuard) {
			t.Errorf("%s: err = %v, want ErrInvalidWireGuard", name, err)
		}
	}
}

func TestWireGuardTunnelUsesTheEndpointIP(t *testing.T) {
	w := wireGuardFile{resolver: net.DefaultResolver}
	tc, err := w.Tunnel(context.Background(), Credentials{Conf: sampleConf}, Location{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if tc.Endpoint.String() != "203.0.113.7:51820" || tc.Server != "203.0.113.7" {
		t.Errorf("endpoint %s, server %s", tc.Endpoint, tc.Server)
	}
}
