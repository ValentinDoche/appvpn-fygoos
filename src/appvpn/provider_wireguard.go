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

// fallbackDNS is used when a WireGuard file names no IPv4 DNS server.
const fallbackDNS = "1.1.1.1"

// wireGuardFile uses a wg-quick style .conf file from any provider.
type wireGuardFile struct {
	resolver *net.Resolver
}

func (w wireGuardFile) Verify(_ context.Context, c Credentials) error {
	_, _, err := parseWireGuard(c.Conf)
	return err
}

func (w wireGuardFile) Countries(context.Context) ([]Country, error) { return nil, nil }

func (w wireGuardFile) Tunnel(ctx context.Context, c Credentials, _ Location, _ string) (TunnelConfig, error) {
	tc, endpoint, err := parseWireGuard(c.Conf)
	if err != nil {
		return tc, err
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return tc, fmt.Errorf("endpoint %q: %w", endpoint, ErrInvalidWireGuard)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 {
		return tc, fmt.Errorf("endpoint port %q: %w", port, ErrInvalidWireGuard)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		ips, lerr := w.resolver.LookupNetIP(ctx, "ip4", host)
		if lerr != nil || len(ips) == 0 {
			return tc, fmt.Errorf("endpoint %s: %w", host, ErrProviderDown)
		}
		ip = ips[0]
	}
	if ip = ip.Unmap(); !ip.Is4() {
		return tc, fmt.Errorf("endpoint %s must be IPv4: %w", host, ErrInvalidWireGuard)
	}
	tc.Endpoint = netip.AddrPortFrom(ip, uint16(p))
	tc.Server = host
	return tc, nil
}

// parseWireGuard reads [Interface] PrivateKey, Address, DNS and [Peer]
// PublicKey, PresharedKey, Endpoint. App VPN does the routing itself, so
// AllowedIPs is ignored.
func parseWireGuard(text string) (TunnelConfig, string, error) {
	var tc TunnelConfig
	var endpoint, section string
	sc := bufio.NewScanner(strings.NewReader(text))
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
			tc.Address = firstIPv4Prefix(value)
		case "interface.dns":
			tc.DNS = firstIPv4(value)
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

func firstIPv4Prefix(list string) netip.Prefix {
	for _, s := range strings.Split(list, ",") {
		s = strings.TrimSpace(s)
		if p, err := netip.ParsePrefix(s); err == nil && p.Addr().Is4() {
			return p
		}
		if a, err := netip.ParseAddr(s); err == nil && a.Is4() {
			return netip.PrefixFrom(a, 32)
		}
	}
	return netip.Prefix{}
}

func firstIPv4(list string) netip.Addr {
	for _, s := range strings.Split(list, ",") {
		if a, err := netip.ParseAddr(strings.TrimSpace(s)); err == nil && a.Is4() {
			return a
		}
	}
	return netip.Addr{}
}
