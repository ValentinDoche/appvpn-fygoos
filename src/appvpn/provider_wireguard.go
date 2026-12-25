package appvpn

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

const (
	// fallbackDNS is used when a file or its server gives no DNS server that can be
	// asked through the tunnel.
	fallbackDNS = "1.1.1.1"
	// An MTU outside this range in a file is ignored.
	minMTU = 1280
	maxMTU = 1500
)

// maxConf is the size of the largest file accepted.
const maxConf = 32 << 10

// Classes of the files that can't be used.
const (
	codeInvalidFile    = "invalid_file"
	codeFileTooLarge   = "file_too_large"
	codeFileNoEndpoint = "file_no_endpoint"
	codeFileManyPeers  = "file_many_peers"
)

// fileError is ErrInvalidWireGuard with its reason. It never quotes the file.
type fileError struct {
	code   string
	reason string // for the log
	text   string // for the window
}

func (e *fileError) Error() string { return e.reason + ": " + ErrInvalidWireGuard.Error() }
func (e *fileError) Unwrap() error { return ErrInvalidWireGuard }

var (
	errFileTooLarge = &fileError{codeFileTooLarge, "too large", "This file is too large for a WireGuard file. Choose another one."}
	errNotWireGuard = &fileError{codeInvalidFile, "no section", "This is not a WireGuard file. Choose a .conf file from your provider."}
	errNoPrivateKey = &fileError{codeInvalidFile, "no PrivateKey", "This file has no private key. Download it again from your provider."}
	errBadKey       = &fileError{codeInvalidFile, "unusable key", "A key in this file is not valid. Download it again from your provider."}
	errNoAddress    = &fileError{codeInvalidFile, "no IPv4 Address", "This file has no IPv4 address. Ask your provider for a file with IPv4."}
	errBadAddress   = &fileError{codeInvalidFile, "unusable address", "An address in this file is not valid. Download it again from your provider."}
	errNoPeer       = &fileError{codeInvalidFile, "no peer PublicKey", "This file has no server key. Download it again from your provider."}
	errNoEndpoint   = &fileError{codeFileNoEndpoint, "no peer Endpoint", "This file has no server address. Download it again from your provider."}
	errBadEndpoint  = &fileError{codeInvalidFile, "unusable Endpoint", "The server address in this file is not valid. Download it again from your provider."}
	errEndpointIPv6 = &fileError{codeInvalidFile, "Endpoint in IPv6", "The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4."}
	errManyPeers    = &fileError{codeFileManyPeers, "more than one peer", "This file has more than one server. Use a file with one server."}
)

// errServerNotFound: the name of the file's server has no address now.
var errServerNotFound = fmt.Errorf("name not found: %w", ErrProviderDown)

// wireGuardFile uses a wg-quick style .conf file from any provider. The same one
// serves the providers of kind signFile: nothing in a file proves where it comes
// from, so that is not checked.
type wireGuardFile struct {
	resolver *net.Resolver
}

func (w wireGuardFile) Verify(_ context.Context, c Credentials) error {
	_, endpoint, err := parseWireGuard(c.Conf)
	if err != nil {
		return err
	}
	_, _, err = splitEndpoint(endpoint)
	return err
}

func (w wireGuardFile) Countries(context.Context) ([]Country, error) { return nil, nil }

// Tunnels has one candidate, the endpoint of the file, even when it failed.
func (w wireGuardFile) Tunnels(ctx context.Context, c Credentials, _ Location, _ []string) ([]TunnelConfig, error) {
	tc, endpoint, servers, err := readWireGuard(c.Conf)
	if err != nil {
		return nil, err
	}
	own, err := readOwnNetworks()
	if err != nil {
		return nil, fmt.Errorf("WireGuard file: the addresses of the NAS cannot be read: %w", err)
	}
	if tc.DNS = own.tunnelDNS(servers, tc.Address.Addr()); !tc.DNS.IsValid() {
		return nil, fmt.Errorf("WireGuard file: its DNS: %w", errOwnNetwork)
	}
	host, port, err := splitEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		ips, lerr := w.resolver.LookupNetIP(ctx, "ip4", host)
		if lerr != nil || len(ips) == 0 {
			return nil, errServerNotFound
		}
		ip = ips[0]
	}
	if ip = ip.Unmap(); !ip.Is4() {
		return nil, errEndpointIPv6
	}
	tc.Endpoint = netip.AddrPortFrom(ip, port)
	tc.Server = host
	return []TunnelConfig{tc}, nil
}

// splitEndpoint reads host:port. The host is a name or an IPv4 address. Its
// errors, as those of the parser, never quote a value of the file.
func splitEndpoint(endpoint string) (host string, port uint16, err error) {
	host, p, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" {
		return "", 0, errBadEndpoint
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return "", 0, errBadEndpoint
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		switch ip = ip.Unmap(); {
		case checkHost(ip) != nil:
			return "", 0, errBadEndpoint
		case !ip.Is4():
			return "", 0, errEndpointIPv6
		}
	}
	return host, uint16(n), nil
}

// parseWireGuard is readWireGuard without the DNS servers that come after the one
// of the tunnel.
func parseWireGuard(text string) (TunnelConfig, string, error) {
	tc, endpoint, _, err := readWireGuard(text)
	return tc, endpoint, err
}

// readWireGuard reads [Interface] PrivateKey, Address, DNS, MTU and [Peer]
// PublicKey, PresharedKey, Endpoint. App VPN does the routing itself, so
// AllowedIPs and the prefix length of Address are ignored: "/24" would send
// the whole NAS's traffic for that network into the tunnel. Address and DNS
// may be lists and may be repeated: the first IPv4 one counts, but for a DNS that
// is the Address, which the NAS would keep. All the DNS servers are returned too,
// fallbackDNS last. A second [Peer] is refused, even without a key: its Endpoint
// would replace the first one. The endpoint is returned with an error too, as far as it was read.
func readWireGuard(text string) (tc TunnelConfig, endpoint string, servers []netip.Addr, err error) {
	var r wireGuardReader
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	for sc.Scan() {
		if err := r.line(sc.Text()); err != nil {
			return r.tc, r.endpoint, nil, err
		}
	}
	if sc.Err() != nil { // a line far too long
		return r.tc, r.endpoint, nil, errNotWireGuard
	}
	if err := r.finish(); err != nil {
		return r.tc, r.endpoint, nil, err
	}
	return r.tc, r.endpoint, r.servers, nil
}

// wireGuardReader is what was read of a file so far.
type wireGuardReader struct {
	tc       TunnelConfig
	endpoint string
	servers  []netip.Addr // DNS

	section   string
	wireGuard bool // it has one of our sections
	peers     int
}

func (r *wireGuardReader) line(line string) error {
	if i := strings.IndexAny(line, "#;"); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "[") {
		return r.begin(strings.ToLower(strings.Trim(line, "[] ")))
	}
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return nil
	}
	key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
	if r.section == "peer" && key == "publickey" && r.tc.PeerKey != nil {
		return errManyPeers
	}
	if err := r.set(key, value); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

func (r *wireGuardReader) begin(section string) error {
	r.section = section
	r.wireGuard = r.wireGuard || section == "interface" || section == "peer"
	if section == "peer" {
		r.peers++
	}
	if r.peers > 1 {
		return errManyPeers
	}
	return nil
}

// set takes a value of the current section.
func (r *wireGuardReader) set(key, value string) (err error) {
	switch r.section + "." + key {
	case "interface.privatekey":
		r.tc.PrivateKey, err = decodeKey(value)
	case "interface.address":
		if list := allIPv4(value); len(list) > 0 && !r.tc.Address.IsValid() {
			r.tc.Address, err = netip.PrefixFrom(list[0], 32), checkHost(list[0])
		}
	case "interface.dns":
		found := allIPv4(value)
		if len(r.servers) == 0 && len(found) > 0 {
			err = checkHost(found[0])
		}
		r.servers = append(r.servers, found...)
	case "interface.mtu":
		if n, aerr := strconv.Atoi(value); aerr == nil && n >= minMTU && n <= maxMTU {
			r.tc.MTU = n
		}
	case "peer.publickey":
		r.tc.PeerKey, err = decodeKey(value)
	case "peer.presharedkey":
		if value != "" { // some files leave it empty: there is none
			r.tc.PresharedKey, err = decodeKey(value)
		}
	case "peer.endpoint":
		r.endpoint = value
	}
	return err
}

// finish checks that nothing is missing, and chooses the DNS server.
func (r *wireGuardReader) finish() error {
	switch {
	case !r.wireGuard:
		return errNotWireGuard
	case r.tc.PrivateKey == nil:
		return errNoPrivateKey
	case !r.tc.Address.IsValid():
		return errNoAddress
	case r.tc.PeerKey == nil:
		return errNoPeer
	case r.endpoint == "":
		return errNoEndpoint
	}
	r.servers = append(r.servers, netip.MustParseAddr(fallbackDNS))
	// The networks of the NAS may change: Tunnels looks at them each time.
	if r.tc.DNS = (ownNetworks{}).tunnelDNS(r.servers, r.tc.Address.Addr()); !r.tc.DNS.IsValid() {
		return errBadAddress // the fallback as the address, and no other
	}
	return nil
}

// allIPv4 has the IPv4 addresses of a comma-separated list, without their prefix
// length.
func allIPv4(list string) []netip.Addr {
	var res []netip.Addr
	for s := range strings.SplitSeq(list, ",") {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil && p.Addr().Is4() {
			res = append(res, p.Addr())
		} else if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			res = append(res, a)
		}
	}
	return res
}

// checkHost refuses addresses that cannot be one machine on a network.
func checkHost(a netip.Addr) error {
	if a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return errBadAddress
	}
	return nil
}
