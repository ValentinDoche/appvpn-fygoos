package appvpn

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// maxParseTime is far above the few milliseconds of the largest seed: only a
// parser that hangs, or whose time explodes, reaches it.
const maxParseTime = 5 * time.Second

var fileErrors = []*fileError{errFileTooLarge, errNotWireGuard, errNoPrivateKey, errBadKey, errNoAddress, errBadAddress,
	errNoPeer, errNoEndpoint, errBadEndpoint, errEndpointIPv6, errManyPeers}

// fileErrorPrefixes are all that an error may add to its reason: the line, never
// its value.
var fileErrorPrefixes = []string{"", "privatekey: ", "address: ", "dns: ", "publickey: ", "presharedkey: "}

// wireGuardSeeds are the cases of the other tests, and hostile ones.
func wireGuardSeeds() []string {
	const key, peer = "[Interface]\nPrivateKey=" + testKey + "\n", "[Peer]\nPublicKey=" + testPeer + "\n"
	const address, end = "Address=10.2.0.2/32\n", "Endpoint=1.2.3.4:51820\n"
	valid := key + address + peer + end
	seeds := []string{
		sampleConf, valid, confWith(address),
		// Incomplete.
		"", "\n", "[Interface]", "hello = world\n[remote]\na=b", key + peer + end, key + address, key + address + peer,
		"[Interface]\n" + address + peer + end, "[Interface]\nPrivateKey=abc\n", valid + peer, valid + "[Peer]\n",
		// Addresses, DNS and MTU.
		confWith("Address = 192.168.1.50/24"), confWith("Address=fd00::2/128, 10.2.0.2/32, 10.9.9.9/32\nDNS=fd00::1, vpn.example, 10.2.0.1"),
		confWith("Address=10.2.0.2/32\nAddress=fd00::2/128\nDNS=10.2.0.1\nDNS=9.9.9.9"), confWith("Address=::ffff:10.2.0.2/128"),
		confWith("Address=10.2.0.2/33"), confWith("Address=10.2.0.2/-1"), confWith("Address=010.2.0.2"), confWith("Address=,,,"),
		valid + "PresharedKey = # none\n", valid + "PresharedKey=" + testKey + "\nPresharedKey=\n",
		// Endpoints.
		key + address + peer + "Endpoint=vpn.example", key + address + peer + "Endpoint=vpn.example:51820",
		key + address + peer + "Endpoint=:51820", key + address + peer + "Endpoint=h:99999", key + address + peer + "Endpoint=h:0",
		key + address + peer + "Endpoint=h:-1", key + address + peer + "Endpoint=[fd00::1]:1",
		key + address + peer + "Endpoint=[::ffff:1.2.3.4]:1", key + address + peer + "Endpoint=[::ffff:1.2.3.4%eth0]:1",
		key + address + peer + "Endpoint=[fe80::1%eth0]:1", key + address + peer + "Endpoint=1.2.3.4:5:6",
		// A second peer without a key.
		valid + "[Peer]\nEndpoint=9.9.9.9:1\n", "[Peer]\nEndpoint=9.9.9.9:1\n" + valid, valid + "[Interface]\n[ PEER ]\n",
		// Forms of the text.
		"\ufeff" + strings.ReplaceAll(sampleConf, "\n", "\r\n"), "\ufeff\ufeff" + valid, strings.ReplaceAll(valid, "\n", "\r"),
		strings.ToUpper(key) + address, strings.ReplaceAll(valid, "=", " \t=\t "), "  [ interface ]  \n" + valid, "[[peer]]\n" + valid,
		strings.ReplaceAll(valid, "\n", " # comment\n"), strings.ReplaceAll(valid, "\n", ";\n"),
		// Hostile.
		"\x00", "[Interface]\x00\n" + valid, strings.ReplaceAll(valid, "=", "\x00="), strings.ReplaceAll(valid, "\n", "\x00\n"),
		"\xff\xfe[\x00I\x00n\x00t\x00", "[Interface]\nPr\u0131vateKey=" + testKey, "[Interface]\nPrivate\u212aey=" + testKey + "\n" + address + peer + end,
		confWith("Address=\uff11\uff10.2.0.2/32"), key + address + peer + "Endpoint=\u202evpn.example:1", key + address + peer + "Endpoint=\xff\xfe:1",
		key + address + peer + "Endpoint=\x1b[2J:1", "=\n==\n[=\n]=\n[]\n[]=\n",
		strings.Repeat("[Interface]\n[Peer]\n", 500) + valid, strings.Repeat(key, 200) + address + peer + end, strings.Repeat(valid, 50),
		// Huge: 256 KiB, and lines around the longest one that the scanner takes.
		strings.Repeat("a", 256<<10), strings.Repeat("\n", 256<<10), strings.Repeat("[", 60<<10),
		valid + "#" + strings.Repeat("x", 64<<10), valid + "#" + strings.Repeat("x", 64<<10-3),
		confWith("Address=" + strings.Repeat("1,", 30<<10) + "10.2.0.2"), valid + strings.Repeat("DNS=fd00::1,\n", 256<<10/13),
	}
	for _, a := range []string{"127.0.0.1", "0.0.0.0", "224.0.0.1", "239.1.2.3", "255.255.255.255"} {
		seeds = append(seeds, key+address+peer+"Endpoint="+a+":51820", key+address+peer+"Endpoint=[::ffff:"+a+"]:51820",
			confWith("Address="+a+"/32"), confWith("Address=10.2.0.2/32\nDNS="+a))
	}
	for _, a := range []string{"::", "::1", "ff02::1"} {
		seeds = append(seeds, key+address+peer+"Endpoint=["+a+"]:51820")
	}
	for _, mtu := range []string{"0", "1279", "1280", "1420", "1500", "1501", "-1380", "+1380", "99999999999999999999", "0x578", "\u0661\u0663\u0668\u0660"} {
		seeds = append(seeds, confWith("Address=10.2.0.2/32\nMTU="+mtu))
	}
	key32 := bytes.Repeat([]byte{0xfb}, 32)
	for _, k := range []string{
		base64.StdEncoding.EncodeToString(key32), base64.StdEncoding.EncodeToString(key32[:31]),
		base64.StdEncoding.EncodeToString(append(key32, 1)), base64.URLEncoding.EncodeToString(key32),
		base64.RawStdEncoding.EncodeToString(key32), "", "=",
	} {
		seeds = append(seeds, valid+"PresharedKey="+k, strings.Replace(valid, testKey, k, 1), strings.Replace(valid, testPeer, k, 1))
	}
	return seeds
}

// checkWireGuardFile checks what must be true of any file, and returns whether
// it is accepted.
func checkWireGuardFile(t *testing.T, conf string) bool {
	t.Helper()
	start := time.Now()
	tc, endpoint, err := parseWireGuard(conf)
	verified := wireGuardFile{}.Verify(context.Background(), Credentials{Conf: conf})
	if d := time.Since(start); d > maxParseTime {
		t.Errorf("%d bytes read in %s", len(conf), d)
	}
	if verified != nil {
		var file *fileError
		if !errors.As(verified, &file) || !slices.Contains(fileErrors, file) || !errors.Is(verified, ErrInvalidWireGuard) {
			t.Errorf("error without its code: %v", verified)
		} else if !slices.Contains([]string{codeInvalidFile, codeFileNoEndpoint, codeFileManyPeers}, file.code) {
			t.Errorf("code %q", file.code) // codeFileTooLarge is the API's, before the parser
		} else if at, ok := strings.CutSuffix(verified.Error(), file.Error()); !ok || !slices.Contains(fileErrorPrefixes, at) {
			t.Errorf("error with something of the file: %v", verified)
		}
	}
	if err != nil {
		if verified == nil {
			t.Errorf("accepted at the sign-in, then refused: %v", err)
		}
		return false
	}

	if len(tc.PrivateKey) != 32 || len(tc.PeerKey) != 32 {
		t.Errorf("keys of %d and %d bytes", len(tc.PrivateKey), len(tc.PeerKey))
	}
	if n := len(tc.PresharedKey); tc.PresharedKey != nil && n != 32 {
		t.Errorf("preshared key of %d bytes", n)
	}
	if !tc.Address.IsValid() || tc.Address.Bits() != 32 || !isHost(tc.Address.Addr()) {
		t.Errorf("address %s", tc.Address)
	}
	if !isHost(tc.DNS) {
		t.Errorf("dns %s", tc.DNS)
	}
	if tc.MTU != 0 && (tc.MTU < 1280 || tc.MTU > 1500) { // 0: the default one, 1420
		t.Errorf("mtu %d", tc.MTU)
	}
	if endpoint == "" {
		t.Error("no endpoint")
	}
	if verified != nil {
		return false
	}

	if n := peerSections(conf); n != 1 {
		t.Errorf("%d [Peer] sections accepted", n)
	}
	host, port, err := splitEndpoint(endpoint)
	if err != nil || host == "" || port == 0 {
		t.Errorf("endpoint %q: host %q, port %d, err %v", endpoint, host, port, err)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return true // a name: no DNS query in a test
	}
	if !isHost(addr.Unmap()) {
		t.Errorf("endpoint %q accepted", endpoint)
	}
	list, err := wireGuardFile{}.Tunnels(context.Background(), Credentials{Conf: conf}, Location{}, nil)
	if err != nil || len(list) != 1 || !list[0].Endpoint.Addr().Is4() || list[0].Endpoint.Port() != port {
		t.Errorf("endpoint %q: tunnels to %v, err %v", endpoint, serverNames(list), err)
	}
	return true
}

// peerSections counts them on its own, not with the parser, which is tested here.
func peerSections(conf string) int {
	n := 0
	for _, line := range strings.Split(strings.TrimPrefix(conf, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line, _, _ = strings.Cut(line, ";")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.ToLower(strings.Trim(line, "[] ")) == "peer" {
			n++
		}
	}
	return n
}

// isHost says it on its own, not with checkHost, which is tested here.
func isHost(a netip.Addr) bool {
	if !a.Is4() {
		return false
	}
	b := a.As4()
	return b[0] != 127 && (b[0] < 224 || b[0] > 239) && b != [4]byte{} && b != [4]byte{255, 255, 255, 255}
}

func FuzzParseWireGuard(f *testing.F) {
	for _, conf := range wireGuardSeeds() {
		f.Add(conf)
	}
	f.Fuzz(func(t *testing.T, conf string) {
		accepted := checkWireGuardFile(t, conf)
		if strings.HasPrefix(conf, "\ufeff") || len(conf) > 60<<10 {
			return // a line near the longest one changes class with one more byte
		}
		// The same file saved by a Windows editor.
		windows := "\ufeff" + strings.ReplaceAll(conf, "\n", "\r\n")
		a, endpointA, errA := parseWireGuard(conf)
		b, endpointB, errB := parseWireGuard(windows)
		if checkWireGuardFile(t, windows) != accepted || endpointA != endpointB || (errA == nil) != (errB == nil) ||
			!bytes.Equal(a.PrivateKey, b.PrivateKey) || !bytes.Equal(a.PeerKey, b.PeerKey) || !bytes.Equal(a.PresharedKey, b.PresharedKey) ||
			a.Address != b.Address || a.DNS != b.DNS || a.MTU != b.MTU {
			t.Errorf("read differently with a BOM and CRLF: %v, %v", errA, errB)
		}
	})
}

func TestTheSeedsOfTheFuzzReachBothAcceptedAndRefusedFiles(t *testing.T) {
	accepted := 0
	seeds := wireGuardSeeds()
	for _, conf := range seeds {
		if checkWireGuardFile(t, conf) {
			accepted++
		}
	}
	if accepted < 10 || len(seeds)-accepted < 10 {
		t.Errorf("%d of %d seeds accepted", accepted, len(seeds))
	}
}

func TestTheErrorOfAFileNeverQuotesAKey(t *testing.T) {
	const start = "[Interface]\nPrivateKey=" + testKey + "\nAddress=10.2.0.2/32\n[Peer]\nPublicKey=" + testPeer + "\n"
	secret := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	for name, conf := range map[string]string{
		"key cut short":  strings.Replace(start, testKey, secret[:20], 1),
		"key as address": strings.Replace(start, "10.2.0.2/32", secret, 1),
		"no endpoint":    strings.Replace(start, testKey, secret, 1),
	} {
		err := wireGuardFile{}.Verify(context.Background(), Credentials{Conf: conf})
		if err == nil || strings.Contains(err.Error(), secret[:20]) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// No DNS query leaves the test.
	offline := &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("offline")
	}}
	bare := strings.Repeat("Ab1", 14) // could be a host name
	for _, value := range []string{secret, bare} {
		for _, endpoint := range []string{value, value + ":51820", value + ":" + value, ":" + value, "1.2.3.4:" + value,
			"[" + value, "[" + value + "]:1", "[fd00::1%" + value + "]:51820", "vpn.example:1:" + value} {
			_, err := wireGuardFile{resolver: offline}.Tunnels(context.Background(), Credentials{Conf: start + "Endpoint=" + endpoint}, Location{}, nil)
			if err == nil || strings.Contains(strings.ToLower(err.Error()), strings.ToLower(value)) {
				t.Errorf("Endpoint=%s: %v", endpoint, err)
			}
		}
	}
}
