package appvpn

import (
	"net/netip"
	"testing"
)

func TestADNSThatTheNASWouldKeepIsNotTakenForTheTunnel(t *testing.T) {
	own := ownNetworks{netip.MustParsePrefix("192.168.1.10/24"), netip.MustParsePrefix("172.17.0.1/16"), netip.MustParsePrefix("10.9.0.4/31"),
		netip.MustParsePrefix("198.51.100.7/32"), netip.MustParsePrefix("127.0.0.1/8")}
	tunnel := netip.MustParseAddr("10.8.0.6")
	const none = "invalid IP"
	for _, c := range []struct {
		servers []string
		want    string
	}{
		{[]string{"10.8.0.1", "9.9.9.9"}, "10.8.0.1"},
		{[]string{"10.8.0.6", "10.8.0.1"}, "10.8.0.1"}, // the tunnel's own address
		{[]string{"10.8.0.6"}, none},
		{[]string{"192.168.1.10", "198.51.100.7", "172.17.0.1"}, none},      // the NAS
		{[]string{"192.168.1.255", "172.17.255.255", "9.9.9.9"}, "9.9.9.9"}, // everyone on its networks
		{[]string{"192.168.1.1"}, "192.168.1.1"},                            // sent to the tunnel, whoever has it at home
		{[]string{"10.9.0.5"}, "10.9.0.5"},
		{[]string{"198.51.100.255"}, "198.51.100.255"},
		{[]string{"fd00::1", "127.0.0.53", "0.0.0.0", "255.255.255.255", "224.0.0.1"}, none},
		{nil, none},
	} {
		var servers []netip.Addr
		for _, s := range c.servers {
			servers = append(servers, netip.MustParseAddr(s))
		}
		if got := own.tunnelDNS(servers, tunnel).String(); got != c.want {
			t.Errorf("%v: %s, want %s", c.servers, got, c.want)
		}
	}
}
