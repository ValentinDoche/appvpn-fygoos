package appvpn

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// notRoot keeps a test that gives keys to the real kernel away from a machine
// where this would work.
func notRoot(t *testing.T) {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("root could change the tunnel of this machine")
	}
}

func noTunnel(t *testing.T) {
	t.Helper()
	if _, err := net.InterfaceByName(tunnelIf); err == nil {
		t.Skip(tunnelIf + " exists on this machine")
	}
}

func fileTunnel() TunnelConfig {
	return TunnelConfig{PrivateKey: fill(1), PeerKey: fill(2), Endpoint: netip.MustParseAddrPort("203.0.113.7:51820"),
		Address: netip.MustParsePrefix("192.168.1.50/24"), DNS: netip.MustParseAddr("10.2.0.1")}
}

func lines(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

// removeTunnel is all that a removal of the tunnel runs.
var removeTunnel = []string{
	"ip route del default dev appvpn0 table 5180",
	"ip route del default dev appvpn0 table 5181",
	"ip link del appvpn0",
	// Then what guards its address.
	"iptables -w 5 -t mangle -F APPVPN_SRC",
	"iptables -w 5 -t mangle -F APPVPN_DST",
	"ip -4 rule show",
}

// ipOnly answers as a machine where only ip matters.
func ipOnly(script string) map[string]string {
	return map[string]string{"ip": script, "iptables": "", "iptables-restore": ""}
}

func TestTheInterfaceGetsASingleAddressWhateverThePrefixOfTheFile(t *testing.T) {
	for mtu, want := range map[int]string{0: "1420", 1280: "1280"} {
		calls := fakeCommands(t, ipOnly(""))
		tc := fileTunnel()
		tc.MTU = mtu
		if err := configureLink(tc); err != nil {
			t.Fatal(err)
		}
		expectCalls(t, "configure", lines(calls()),
			"iptables-restore -w 5 --noflush", "iptables -w 5 -t mangle -C POSTROUTING -j APPVPN_SRC",
			"iptables -w 5 -t mangle -C PREROUTING -j APPVPN_DST",
			"ip -4 rule show", "ip -4 rule add priority 5098 from 192.168.1.50 lookup 5181",
			"ip addr replace 192.168.1.50/32 dev appvpn0", "ip link set appvpn0 mtu "+want+" up")
	}
}

func TestAnInterfaceThatCannotBeConfiguredIsAnError(t *testing.T) {
	for _, failing := range []string{"addr", "link"} {
		fakeCommands(t, ipOnly(`case "$1" in `+failing+`) echo refused >&2; exit 2;; esac`))
		if err := configureLink(fileTunnel()); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: err = %v", failing, err)
		}
	}
}

func TestBothTablesLeadToTheTunnelOrItIsAnError(t *testing.T) {
	calls := fakeCommands(t, map[string]string{"ip": ""})
	if err := routeTunnel(); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, "route", lines(calls()),
		"ip route replace default dev appvpn0 table 5180", "ip route replace default dev appvpn0 table 5181")
	for _, table := range []string{appsTable, dnsTable} {
		fakeCommands(t, map[string]string{"ip": `case "$*" in *"table ` + table + `") exit 2;; esac`})
		if routeTunnel() == nil {
			t.Errorf("table %s: no error", table)
		}
	}
}

func TestTheRemovalOfTheTunnelKeepsTheRoutesThatBlock(t *testing.T) {
	calls := fakeCommands(t, ipOnly("exit 2")) // nothing there: still tries each one
	tunnelDown()
	expectCalls(t, "tunnel down", lines(calls()), removeTunnel...)
}

func TestATunnelThatCannotBeCreatedIsNotConfigured(t *testing.T) {
	calls := fakeCommands(t, ipOnly(`case "$*" in "link add"*) echo unknown type >&2; exit 2;; esac`))
	if err := tunnelUp(fileTunnel()); err == nil || !strings.Contains(err.Error(), "unknown type") {
		t.Errorf("err = %v", err)
	}
	expectCalls(t, "tunnel up", lines(calls()), append(slices.Clone(removeTunnel), "ip link add appvpn0 type wireguard")...)
}

func TestATunnelWithoutItsKeysIsNeitherStartedNorRouted(t *testing.T) {
	notRoot(t)
	calls := fakeCommands(t, ipOnly(""))
	if tunnelUp(fileTunnel()) == nil {
		t.Error("set up without the rights to do it")
	}
	expectCalls(t, "tunnel up", lines(calls()), append(slices.Clone(removeTunnel), "ip link add appvpn0 type wireguard")...)

	calls = fakeCommands(t, ipOnly(""))
	if repairTunnel(fileTunnel()) == nil {
		t.Error("repaired without the rights to do it")
	}
	if calls() != "" {
		t.Errorf("repair that failed at once: %s", calls())
	}
}

func TestTheTunnelIsRoutedOnlyWhenBothTablesLeadToIt(t *testing.T) {
	const apps, dns = "default dev appvpn0 table 5180 scope link", "default dev appvpn0 table 5181 scope link"
	const blocks = "unreachable default table 5180 metric 4278198272\nunreachable default table 5181 metric 4278198272"
	for out, want := range map[string]bool{
		apps + "\n" + dns + "\n" + blocks: true,
		apps + "\n" + blocks:              false,
		dns + "\n" + blocks:               false,
		blocks:                            false,
		"":                                false,
	} {
		fakeCommands(t, map[string]string{"ip": "echo '" + out + "'"})
		if got, err := tunnelRouted(); err != nil || got != want {
			t.Errorf("%q: routed %v, err %v", out, got, err)
		}
	}
	fakeCommands(t, map[string]string{"ip": "echo '" + apps + "\n" + dns + "'; exit 1"})
	if got, err := tunnelRouted(); err == nil || got {
		t.Errorf("ip failed: routed %v, err %v", got, err)
	}
}

func TestARouteThatOnlyLooksLikeTheTunnelsIsNotCounted(t *testing.T) {
	for _, line := range []string{
		"default dev appvpn01 table 5180", "default dev appvpn0", "default dev appvpn0 table", "default via 10.0.0.1 dev appvpn0 table 5180",
		"10.0.0.0/8 dev appvpn0 table 5180", "unreachable default dev appvpn0 table 5180", "default", "table 5180",
	} {
		if got := tunnelTables(line); len(got) != 0 {
			t.Errorf("%q: tables %v", line, got)
		}
	}
}

func TestWithoutAnInterfaceThereIsNoTunnelNorTraffic(t *testing.T) {
	noTunnel(t)
	if st, err := readTunnel(); err != nil || st != (tunnelState{}) {
		t.Errorf("state %+v, err %v", st, err)
	}
	if n := tunnelCounter("rx_bytes"); n != 0 {
		t.Errorf("%d bytes received", n)
	}
}

func TestOnlyANewHandshakeShowsThatTheTunnelIsAlive(t *testing.T) {
	start := time.Now()
	first := start.Add(-time.Minute)
	tun := liveTunnel{repaired: start}
	tun.saw(time.Time{}, start)
	if !tun.alive.IsZero() || tun.repaired.IsZero() {
		t.Errorf("no handshake: %+v", tun)
	}
	tun.saw(first, start)
	if tun.alive != start || tun.handshake != first || !tun.repaired.IsZero() {
		t.Errorf("first handshake: %+v", tun)
	}
	tun.repaired = start.Add(time.Second)
	for name, h := range map[string]time.Time{"same handshake": first, "handshake gone": {}} {
		tun.saw(h, start.Add(time.Minute))
		if tun.alive != start || tun.handshake != first || tun.repaired.IsZero() {
			t.Errorf("%s: %+v", name, tun)
		}
	}
	older := first.Add(-time.Hour) // the clock was set back
	tun.saw(older, start.Add(2*time.Minute))
	if tun.alive != start.Add(2*time.Minute) || tun.handshake != older || !tun.repaired.IsZero() {
		t.Errorf("another handshake: %+v", tun)
	}
}
