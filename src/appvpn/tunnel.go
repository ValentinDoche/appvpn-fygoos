//go:build linux

package appvpn

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMTU = 1420
	// encryptedMark is set on the tunnel's own encrypted packets: they keep
	// the app's socket owner, and the kill switch must let them out.
	encryptedMark    = 0x5c1
	encryptedMarkStr = "0x5c1/0xfff"
)

// linked is tc with what the server of an OpenVPN tunnel gave.
func (tc TunnelConfig) linked(link tunnelLink) TunnelConfig {
	if tc.OpenVPN != nil {
		tc.Address, tc.DNS, tc.MTU = netip.PrefixFrom(link.address, 32), link.dns, link.mtu
	}
	return tc
}

// tunnelUp creates the WireGuard interface and configures it. The server is
// asked for a handshake at once, but nothing is routed to the tunnel yet.
func tunnelUp(tc TunnelConfig) error {
	tunnelDown()
	if err := run("ip", "link", "add", tunnelIf, "type", "wireguard"); err != nil {
		return err
	}
	return configureTunnel(tc)
}

// configureTunnel sets the interface, whatever is already there. Setting the peer again drops its session: a new handshake follows at
// once, instead of up to 2 minutes later.
func configureTunnel(tc TunnelConfig) error {
	if err := wgSet(tunnelIf, tc.PrivateKey, tc.PeerKey, tc.PresharedKey, tc.Endpoint, encryptedMark); err != nil {
		return err
	}
	return configureLink(tc)
}

// configureLink sets the address and starts the interface, once nothing that
// bears this address can leave by the home connection. The address is
// always a /32: a shorter prefix would add a route for the whole NAS and could
// cut it off its own network.
func configureLink(tc TunnelConfig) error {
	mtu := tc.MTU
	if mtu == 0 {
		mtu = defaultMTU
	}
	if err := guardAddress(tc.Address.Addr()); err != nil {
		return err
	}
	var b batch
	b.run("ip", "addr", "replace", netip.PrefixFrom(tc.Address.Addr(), 32).String(), "dev", tunnelIf)
	b.run("ip", "link", "set", tunnelIf, "mtu", strconv.Itoa(mtu), "up")
	return b.err()
}

// routeTunnel leads the apps' tables to the tunnel.
func routeTunnel() error {
	var b batch
	b.run("ip", "route", "replace", "default", "dev", tunnelIf, "table", appsTable)
	b.run("ip", "route", "replace", "default", "dev", tunnelIf, "table", dnsTable)
	return b.err()
}

// repairTunnel puts back what the kernel dropped with the interface (its routes
// go when it is set down). Nothing is removed first: the apps never lose the
// routes that block them.
func repairTunnel(tc TunnelConfig) error {
	if err := configureTunnel(tc); err != nil {
		return err
	}
	return routeTunnel()
}

// tunnelRouted reports whether both tables have their route to the tunnel.
func tunnelRouted() (bool, error) {
	// All tables: ip fails on one that is empty.
	out, err := output("", "ip", ipv4, "route", "show", "table", "all", "default")
	if err != nil {
		return false, err
	}
	tables := tunnelTables(out)
	return slices.Contains(tables, appsTable) && slices.Contains(tables, dnsTable), nil
}

// tunnelTables returns the tables whose default route is the tunnel, from
// lines such as "default dev appvpn0 table 5180 scope link".
func tunnelTables(out string) []string {
	var tables []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		i := slices.Index(f, "table")
		if len(f) > 2 && f[0] == "default" && f[1] == "dev" && f[2] == tunnelIf && i > 0 && i+1 < len(f) {
			tables = append(tables, f[i+1])
		}
	}
	return tables
}

func tunnelDown() {
	// Only the tunnel's own routes: the tables may hold a blocking one.
	remove("ip", "route", "del", "default", "dev", tunnelIf, "table", appsTable)
	remove("ip", "route", "del", "default", "dev", tunnelIf, "table", dnsTable)
	remove("ip", "link", "del", tunnelIf)
	unguardAddress()
}

// tunnelState is what the kernel says of the tunnel, and the client for OpenVPN.
type tunnelState struct {
	exists, up bool
	// handshake is the last one, zero when there was none. For OpenVPN: when the
	// tunnel last showed that it works, see health.
	handshake time.Time
	link      tunnelLink // OpenVPN only, once there is a handshake
	ended     error      // OpenVPN only: why the client has ended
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
	routed    bool      // the apps are sent to it
	since     time.Time // connected since, on the monotonic clock
	lost      bool      // to be replaced, even when no other server can be found
	handshake time.Time // as last read, on the wall clock
	// alive is when handshake last changed, on the monotonic clock: setting the
	// NAS's clock does not make the tunnel look dead.
	alive    time.Time
	repaired time.Time // no handshake since this repair; zero: none needed
	port     tunnelPort
}

// saw takes a handshake read at now.
func (t *liveTunnel) saw(handshake, now time.Time) {
	if !handshake.IsZero() && !handshake.Equal(t.handshake) {
		t.handshake, t.alive, t.repaired = handshake, now, time.Time{}
	}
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
