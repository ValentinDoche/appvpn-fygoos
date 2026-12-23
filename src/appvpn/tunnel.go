//go:build linux

package appvpn

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	tunnelIf   = "appvpn0"
	defaultMTU = 1420
	// encryptedMark is set on the tunnel's own encrypted packets: they keep
	// the app's socket owner, and the kill switch must let them out.
	encryptedMark    = 0x5c1
	encryptedMarkStr = "0x5c1/0xfff"
)

// tunnelUp creates the WireGuard interface, configures it and routes the
// apps' tables through it. The address is always a /32: a shorter prefix
// would add a route for the whole NAS and could cut it off its own network.
func tunnelUp(tc TunnelConfig) error {
	tunnelDown()
	if err := run("ip", "link", "add", tunnelIf, "type", "wireguard"); err != nil {
		return err
	}
	if err := wgSet(tunnelIf, tc.PrivateKey, tc.PeerKey, tc.PresharedKey, tc.Endpoint, encryptedMark); err != nil {
		return err
	}
	mtu := tc.MTU
	if mtu == 0 {
		mtu = defaultMTU
	}
	var b batch
	b.run("ip", "addr", "add", netip.PrefixFrom(tc.Address.Addr(), 32).String(), "dev", tunnelIf)
	b.run("ip", "link", "set", tunnelIf, "mtu", strconv.Itoa(mtu), "up")
	b.run("ip", "route", "replace", "default", "dev", tunnelIf, "table", appsTable)
	b.run("ip", "route", "replace", "default", "dev", tunnelIf, "table", dnsTable)
	return b.err()
}

func tunnelDown() {
	// Only the tunnel's own routes: the tables may hold a blocking one.
	remove("ip", "route", "del", "default", "dev", tunnelIf, "table", appsTable)
	remove("ip", "route", "del", "default", "dev", tunnelIf, "table", dnsTable)
	remove("ip", "link", "del", tunnelIf)
}

// tunnelState is what the kernel says of the tunnel.
type tunnelState struct {
	exists, up bool
	handshake  time.Time // the last one, zero when there was none
}

// readTunnel reads the tunnel's interface and its last handshake.
func readTunnel() (tunnelState, error) {
	st, err := readLink()
	if err != nil || !st.exists {
		return st, err
	}
	peers, err := wgStatus(tunnelIf)
	if err == nil && len(peers) > 0 {
		st.handshake = peers[0].handshake
	}
	return st, err
}

// readLink reads the interface alone.
func readLink() (tunnelState, error) {
	ifs, err := net.Interfaces()
	for _, i := range ifs {
		if i.Name == tunnelIf {
			return tunnelState{exists: true, up: i.Flags&net.FlagUp != 0}, nil
		}
	}
	return tunnelState{}, err
}

// liveTunnel is the tunnel in place, whatever the state shown to the user.
type liveTunnel struct {
	TunnelConfig
}

// tunnelCounter reads rx_bytes or tx_bytes of the tunnel (0 when down).
func tunnelCounter(name string) uint64 {
	data, err := os.ReadFile(filepath.Join("/sys/class/net", tunnelIf, "statistics", name))
	if err != nil {
		return 0
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0
	}
	return v
}
