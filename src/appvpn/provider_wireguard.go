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
	// fallbackDNS is used when a WireGuard file names no IPv4 DNS server.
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
	tc, endpoint, err := parseWireGuard(c.Conf)
	if err != nil {
		return nil, err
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

// parseWireGuard reads [Interface] PrivateKey, Address, DNS, MTU and [Peer]
// PublicKey, PresharedKey, Endpoint. App VPN does the routing itself, so
// AllowedIPs and the prefix length of Address are ignored: "/24" would send
// the whole NAS's traffic for that network into the tunnel. Address and DNS
// may be lists and may be repeated: the first IPv4 one counts. A second [Peer]
// is refused, even without a key: its Endpoint would replace the first one. The
// endpoint is returned with an error too, as far as it was read.
func parseWireGuard(text string) (TunnelConfig, string, error) {
	var tc TunnelConfig
	var endpoint, section string
	wireGuard := false // it has one of our sections
	peers := 0
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Trim(line, "[] "))
			wireGuard = wireGuard || section == "interface" || section == "peer"
			if section == "peer" {
				peers++
			}
			if peers > 1 {
				return tc, endpoint, errManyPeers
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		var err error
		switch section + "." + key {
		case "interface.privatekey":
			tc.PrivateKey, err = decodeKey(value)
		case "interface.address":
			if a := firstIPv4(value); a.IsValid() && !tc.Address.IsValid() {
				tc.Address, err = netip.PrefixFrom(a, 32), checkHost(a)
			}
		case "interface.dns":
			if a := firstIPv4(value); a.IsValid() && !tc.DNS.IsValid() {
				tc.DNS, err = a, checkHost(a)
			}
		case "interface.mtu":
			if n, aerr := strconv.Atoi(value); aerr == nil && n >= minMTU && n <= maxMTU {
				tc.MTU = n
			}
		case "peer.publickey":
			if tc.PeerKey != nil {
				return tc, endpoint, errManyPeers
			}
			tc.PeerKey, err = decodeKey(value)
		case "peer.presharedkey":
			if value != "" { // some files leave it empty: there is none
				tc.PresharedKey, err = decodeKey(value)
			}
		case "peer.endpoint":
			endpoint = value
		}
		if err != nil {
			return tc, endpoint, fmt.Errorf("%s: %w", key, err)
		}
	}
	switch {
	case sc.Err() != nil || !wireGuard: // or a line far too long
		return tc, endpoint, errNotWireGuard
	case tc.PrivateKey == nil:
		return tc, endpoint, errNoPrivateKey
	case !tc.Address.IsValid():
		return tc, endpoint, errNoAddress
	case tc.PeerKey == nil:
		return tc, endpoint, errNoPeer
	case endpoint == "":
		return tc, "", errNoEndpoint
	}
	if !tc.DNS.IsValid() {
		tc.DNS = netip.MustParseAddr(fallbackDNS)
	}
	return tc, endpoint, nil
}

// firstIPv4 is the first IPv4 address of a comma-separated list, without its
// prefix length.
func firstIPv4(list string) netip.Addr {
	for _, s := range strings.Split(list, ",") {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil && p.Addr().Is4() {
			return p.Addr()
		}
		if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			return a
		}
	}
	return netip.Addr{}
}

// checkHost refuses addresses that cannot be one machine on a network.
func checkHost(a netip.Addr) error {
	if a.IsUnspecified() || a.IsLoopback() || a.IsMulticast() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return errBadAddress
	}
	return nil
}
