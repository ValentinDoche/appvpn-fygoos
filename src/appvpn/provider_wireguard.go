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

// wireGuardFile uses a wg-quick style .conf file from any provider.
type wireGuardFile struct {
	resolver *net.Resolver
}

func (w wireGuardFile) Verify(_ context.Context, c Credentials) error {
	_, _, err := parseWireGuard(c.Conf)
	return err
}

func (w wireGuardFile) Countries(context.Context) ([]Country, error) { return nil, nil }

// Tunnels has one candidate, the endpoint of the file, even when it failed.
func (w wireGuardFile) Tunnels(ctx context.Context, c Credentials, _ Location, _ []string) ([]TunnelConfig, error) {
	tc, endpoint, err := parseWireGuard(c.Conf)
	if err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return nil, fmt.Errorf("endpoint %q: %w", endpoint, ErrInvalidWireGuard)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return nil, fmt.Errorf("endpoint port %q: %w", port, ErrInvalidWireGuard)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		ips, lerr := w.resolver.LookupNetIP(ctx, "ip4", host)
		if lerr != nil || len(ips) == 0 {
			return nil, fmt.Errorf("endpoint %s: %w", host, ErrProviderDown)
		}
		ip = ips[0]
	}
	if ip = ip.Unmap(); !ip.Is4() {
		return nil, fmt.Errorf("endpoint %s must be IPv4: %w", host, ErrInvalidWireGuard)
	}
	tc.Endpoint = netip.AddrPortFrom(ip, uint16(p))
	tc.Server = host
	return []TunnelConfig{tc}, nil
}

func (w wireGuardFile) Tunnel(ctx context.Context, c Credentials, loc Location, _ string) (TunnelConfig, error) {
	return firstTunnel(w.Tunnels(ctx, c, loc, nil))
}

// parseWireGuard reads [Interface] PrivateKey, Address, DNS, MTU and [Peer]
// PublicKey, PresharedKey, Endpoint. App VPN does the routing itself, so
// AllowedIPs and the prefix length of Address are ignored: "/24" would send
// the whole NAS's traffic for that network into the tunnel. Address and DNS
// may be lists and may be repeated: the first IPv4 one counts.
func parseWireGuard(text string) (TunnelConfig, string, error) {
	var tc TunnelConfig
	var endpoint, section string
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
				return tc, "", fmt.Errorf("more than one peer: %w", ErrInvalidWireGuard)
			}
			tc.PeerKey, err = decodeKey(value)
		case "peer.presharedkey":
			tc.PresharedKey, err = decodeKey(value)
		case "peer.endpoint":
			endpoint = value
		}
		if err != nil {
			return tc, "", fmt.Errorf("%s: %w", key, err)
		}
	}
	if err := sc.Err(); err != nil {
		return tc, "", fmt.Errorf("%w: %w", ErrInvalidWireGuard, err)
	}
	switch {
	case tc.PrivateKey == nil:
		return tc, "", fmt.Errorf("no PrivateKey: %w", ErrInvalidWireGuard)
	case !tc.Address.IsValid():
		return tc, "", fmt.Errorf("no IPv4 Address: %w", ErrInvalidWireGuard)
	case tc.PeerKey == nil:
		return tc, "", fmt.Errorf("no peer PublicKey: %w", ErrInvalidWireGuard)
	case endpoint == "":
		return tc, "", fmt.Errorf("no peer Endpoint: %w", ErrInvalidWireGuard)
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
		return fmt.Errorf("%s: %w", a, ErrInvalidWireGuard)
	}
	return nil
}
