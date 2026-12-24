package appvpn

import (
	"context"
	"errors"
	"net"
	"strings"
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

func TestAnEmptyPresharedKeyIsNoPresharedKey(t *testing.T) {
	for _, line := range []string{"PresharedKey =", "PresharedKey=", "PresharedKey = # none", "presharedkey =\t"} {
		tc, _, err := parseWireGuard(sampleConf + line + "\n")
		if err != nil || tc.PresharedKey != nil {
			t.Errorf("%q: key %x, err %v", line, tc.PresharedKey, err)
		}
	}
	if tc, _, err := parseWireGuard(sampleConf + "PresharedKey = " + testKey + "\n"); err != nil || len(tc.PresharedKey) != 32 {
		t.Errorf("a key: %x, %v", tc.PresharedKey, err)
	}
	for conf, want := range map[string]error{
		sampleConf + "PresharedKey = abc\n":          errBadKey,
		strings.Replace(sampleConf, testKey, "", 1):  errBadKey,
		strings.Replace(sampleConf, testPeer, "", 1): errBadKey,
	} {
		if _, _, err := parseWireGuard(conf); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", conf, err, want)
		}
	}
}

// The forms that the providers write, with keys of the test. IPVanish's own file
// was not seen: only third parties describe it.
func TestTheFilesOfTheBrandsAreRead(t *testing.T) {
	proton := func(address, dns, more string) string {
		return "[Interface]\n# Key for nas\n# NetShield = 1\n# VPN Accelerator = on\nPrivateKey = " + testKey + "\nAddress = " + address + "\nDNS = " + dns +
			"\n\n[Peer]\n# FR#12\nPublicKey = " + testPeer + "\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = 203.0.113.7:51820\n" + more + "PersistentKeepalive = 25\n"
	}
	ipvanish := "[Interface]\nPrivateKey = " + testKey + "\nAddress = 100.96.0.2/32\nDNS = 198.18.0.1, 198.18.0.2\n\n[Peer]\nPublicKey = " + testPeer +
		"\nPresharedKey =\nAllowedIPs = 0.0.0.0/0\nEndpoint = 203.0.113.7:51820\n"
	for name, c := range map[string]struct{ conf, address, dns string }{
		"Proton VPN": {proton("10.2.0.2/32", "10.2.0.1", ""), "10.2.0.2/32", "10.2.0.1"},
		"Proton VPN with IPv6": {proton("10.2.0.2/32, 2a07:b944::2:2/128", "10.2.0.1, 2a07:b944::2:1", "# Endpoint = [2001:db8::1]:51820\n"),
			"10.2.0.2/32", "10.2.0.1"},
		"IPVanish": {ipvanish, "100.96.0.2/32", "198.18.0.1"},
	} {
		list, err := wireGuardFile{}.Tunnels(context.Background(), Credentials{Conf: c.conf}, Location{}, nil)
		if err != nil || len(list) != 1 {
			t.Errorf("%s: %v, %v", name, list, err)
			continue
		}
		if tc := list[0]; tc.Address.String() != c.address || tc.DNS.String() != c.dns || tc.Endpoint.String() != "203.0.113.7:51820" || tc.PresharedKey != nil {
			t.Errorf("%s: %+v", name, tc)
		}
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

func TestTheAddressOfAFileIsNeverItsDNS(t *testing.T) {
	for dns, want := range map[string]string{"10.2.0.2": fallbackDNS, "10.2.0.2, 10.2.0.1": "10.2.0.1", "10.2.0.2\nDNS = 10.2.0.3": "10.2.0.3"} {
		conf := strings.Replace(sampleConf, "DNS = 10.2.0.1", "DNS = "+dns, 1)
		tc, _, err := parseWireGuard(conf)
		if err != nil || tc.DNS.String() != want {
			t.Errorf("%q: %s, err %v, want %s", dns, tc.DNS, err, want)
		}
		list, err := wireGuardFile{}.Tunnels(context.Background(), Credentials{Conf: conf}, Location{}, nil)
		if err != nil || len(list) != 1 || list[0].DNS.String() != want {
			t.Errorf("%q: tunnels %+v, err %v", dns, list, err)
		}
	}
	conf := strings.NewReplacer("10.2.0.2/32", fallbackDNS, "DNS = 10.2.0.1\n", "").Replace(sampleConf)
	if _, _, err := parseWireGuard(conf); !errors.Is(err, errBadAddress) {
		t.Errorf("nothing is left to ask: %v", err)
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

func TestASecondPeerIsRefusedEvenWithoutAKey(t *testing.T) {
	for name, second := range map[string]string{
		"empty": "[Peer]\n", "endpoint only": "[Peer]\nEndpoint=198.51.100.9:51820\n", "other case": "  [ PEER ]\nEndpoint=198.51.100.9:1\n",
		"after another section": "[Interface]\n[Peer]\nEndpoint=198.51.100.9:1\n", "with a key": "[Peer]\nPublicKey=" + testPeer + "\n",
	} {
		for order, conf := range map[string]string{"last": sampleConf + second, "first": second + sampleConf} {
			if _, _, err := parseWireGuard(conf); !errors.Is(err, errManyPeers) {
				t.Errorf("%s, %s: err = %v, want errManyPeers", name, order, err)
			}
		}
	}
	// A second key in the only section too.
	if _, _, err := parseWireGuard(sampleConf + "PublicKey=" + testPeer + "\n"); !errors.Is(err, errManyPeers) {
		t.Errorf("two keys: err = %v, want errManyPeers", err)
	}
}

func TestAnEndpointThatIsNotAServerIsRefused(t *testing.T) {
	for endpoint, want := range map[string]error{
		"0.0.0.0:51820": errBadEndpoint, "[::]:51820": errBadEndpoint, "[::ffff:0.0.0.0]:51820": errBadEndpoint,
		"127.0.0.1:51820": errBadEndpoint, "127.8.9.10:51820": errBadEndpoint, "[::1]:51820": errBadEndpoint,
		"[::ffff:127.0.0.1]:51820": errBadEndpoint, "224.0.0.1:51820": errBadEndpoint, "239.1.2.3:51820": errBadEndpoint,
		"[ff02::1]:51820": errBadEndpoint, "255.255.255.255:51820": errBadEndpoint,
		"203.0.113.7:0": errBadEndpoint, "vpn.example:0": errBadEndpoint, "vpn.example:00": errBadEndpoint,
		"[2001:db8::1]:51820": errEndpointIPv6,
		"203.0.113.7:51820":   nil, "[::ffff:203.0.113.7]:51820": nil, "192.168.1.9:51820": nil, "vpn.example:51820": nil, "vpn-1.example.:1": nil,
	} {
		conf := strings.Replace(sampleConf, "203.0.113.7:51820", endpoint, 1)
		if err := (wireGuardFile{}).Verify(context.Background(), Credentials{Conf: conf}); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", endpoint, err, want)
		}
	}
}

// dnsServer answers every query for an IPv4 address with this one.
func dnsServer(t *testing.T, ip [4]byte) *net.Resolver {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			end := 12 // of the question: its name, type and class
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5
			if end > n {
				continue
			}
			// Same id, a recursive answer, one question, one record.
			reply := append([]byte{buf[0], buf[1], 0x81, 0x80, 0, 1, 0, 1, 0, 0, 0, 0}, buf[12:end]...)
			reply = append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
			pc.WriteTo(append(reply, ip[:]...), from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp4", pc.LocalAddr().String())
	}}
}

func TestAServerNameIsLookedUp(t *testing.T) {
	w := wireGuardFile{resolver: dnsServer(t, [4]byte{198, 51, 100, 9})}
	conf := strings.Replace(sampleConf, "203.0.113.7", "vpn.example", 1)
	list, err := w.Tunnels(context.Background(), Credentials{Conf: conf}, Location{}, nil)
	if err != nil || len(list) != 1 || list[0].Endpoint.String() != "198.51.100.9:51820" || list[0].Server != "vpn.example" {
		t.Errorf("servers %v, err %v", serverNames(list), err)
	}
}

func TestWireGuardTunnelUsesTheEndpointIP(t *testing.T) {
	w := wireGuardFile{resolver: net.DefaultResolver}
	list, err := w.Tunnels(context.Background(), Credentials{Conf: sampleConf}, Location{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tc := list[0]
	if tc.Endpoint.String() != "203.0.113.7:51820" || tc.Server != "203.0.113.7" {
		t.Errorf("endpoint %s, server %s", tc.Endpoint, tc.Server)
	}
}

func TestWireGuardFileHasOneCandidateEvenAfterItFailed(t *testing.T) {
	w := wireGuardFile{resolver: net.DefaultResolver}
	list, err := w.Tunnels(context.Background(), Credentials{Conf: sampleConf}, Location{}, []string{"203.0.113.7"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Endpoint.String() != "203.0.113.7:51820" {
		t.Errorf("candidates = %v, want the endpoint of the file only", serverNames(list))
	}
}

// confWith is a valid file whose [Interface] holds these lines.
func confWith(lines string) string {
	return "[Interface]\nPrivateKey=" + testKey + "\n" + lines + "\n[Peer]\nPublicKey=" + testPeer + "\nEndpoint=203.0.113.7:51820\n"
}

func TestParseWireGuardAlwaysUsesASingleAddress(t *testing.T) {
	tc, _, err := parseWireGuard(confWith("Address = 192.168.1.50/24"))
	if err != nil || tc.Address.String() != "192.168.1.50/32" {
		t.Errorf("address %s, err %v, want a /32", tc.Address, err)
	}
}

func TestParseWireGuardKeepsTheFirstIPv4OfListsAndRepeatedLines(t *testing.T) {
	for name, lines := range map[string]string{
		"IPv6 line after":  "Address=10.2.0.2/32\nAddress=fd00::2/128\nDNS=10.2.0.1\nDNS=fd00::1",
		"IPv6 line before": "Address=fd00::2/128\nAddress=10.2.0.2/32\nDNS=fd00::1\nDNS=10.2.0.1",
		"two IPv4 lines":   "Address=10.2.0.2/32\nAddress=10.9.9.9/32\nDNS=10.2.0.1\nDNS=9.9.9.9",
		"lists":            "Address=fd00::2/128, 10.2.0.2/32, 10.9.9.9/32\nDNS=fd00::1, vpn.example, 10.2.0.1, 9.9.9.9",
	} {
		tc, _, err := parseWireGuard(confWith(lines))
		if err != nil || tc.Address.String() != "10.2.0.2/32" || tc.DNS.String() != "10.2.0.1" {
			t.Errorf("%s: address %s, dns %s, err %v", name, tc.Address, tc.DNS, err)
		}
	}
}

func TestParseWireGuardRefusesAddressesThatAreNotAHost(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255"} {
		for _, lines := range []string{"Address=" + a + "/32", "Address=10.2.0.2/32\nDNS=" + a} {
			if _, _, err := parseWireGuard(confWith(lines)); !errors.Is(err, ErrInvalidWireGuard) {
				t.Errorf("%q: err = %v, want ErrInvalidWireGuard", lines, err)
			}
		}
	}
}

func TestParseWireGuardAcceptsWindowsFiles(t *testing.T) {
	tc, endpoint, err := parseWireGuard("\ufeff" + strings.ReplaceAll(sampleConf, "\n", "\r\n"))
	if err != nil || endpoint != "203.0.113.7:51820" || tc.DNS.String() != "10.2.0.1" {
		t.Errorf("endpoint %q, dns %s, err %v", endpoint, tc.DNS, err)
	}
}

func TestParseWireGuardHonoursAReasonableMTU(t *testing.T) {
	for value, want := range map[string]int{"1280": 1280, "1380": 1380, "1500": 1500, "1279": 0, "9000": 0, "abc": 0} {
		tc, _, err := parseWireGuard(confWith("Address=10.2.0.2/32\nMTU=" + value))
		if err != nil || tc.MTU != want {
			t.Errorf("MTU %s: got %d, err %v, want %d", value, tc.MTU, err, want)
		}
	}
}
