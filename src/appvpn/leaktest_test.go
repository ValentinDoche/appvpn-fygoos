package appvpn

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	testHome         = "192.0.2.1"
	testHomeResolver = "203.0.113.17"
	testVPN          = "198.51.100.1"
)

func TestTheLeakVerdictNeedsTheHomeAddressAndTheResolver(t *testing.T) {
	const home, vpn, homeDNS, near = testHome, testVPN, testHomeResolver, "203.0.113.99"
	const vpnDNS, vpnNear, other = "198.18.7.10", "198.18.7.20", "198.18.9.9"
	on := leakConditions{connected: true, killSwitch: true, ipv6Blocked: true}
	open := leakConditions{connected: true}
	cut := leakConditions{killSwitch: true, ipv6Blocked: true}
	off := leakConditions{}
	const noLeak, leak, dnsLeak, inconclusive, cutOff = "no leak", "leak", "DNS leak", "inconclusive", "blocked"
	for _, c := range []struct {
		name                       string
		cond                       leakConditions
		ip, resolver               string // the app
		home, homeDNS, expectedDNS string
		ipv6, lookups, shared      bool
		want, shown                string
	}{
		{name: "VPN address and resolver", cond: on, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnDNS},
		{name: "resolver in the expected network", cond: on, ip: vpn, resolver: vpnNear, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnNear},
		{name: "resolver equal to the VPN address", cond: on, ip: vpn, resolver: vpn, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpn},
		{name: "home address", cond: on, ip: home, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: leak, shown: vpnDNS},
		{name: "home address unknown", cond: on, ip: vpn, resolver: vpnDNS, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},
		{name: "home address unknown, IPv6 open", cond: on, ip: vpn, resolver: vpnDNS, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: leak},
		{name: "IPv6 open though blocked", cond: on, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: leak, shown: vpnDNS},
		{name: "IPv6 open, not blocked", cond: open, ip: vpn, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, ipv6: true, want: inconclusive, shown: vpnDNS},
		{name: "address of neither home nor the VPN", cond: on, ip: "198.51.99.1", resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive, shown: vpnDNS},
		{name: "another address of the VPN's network", cond: on, ip: "198.51.100.9", resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: noLeak, shown: vpnDNS},
		{name: "IPv6 resolver of the home network", cond: on, ip: vpn, resolver: "2001:db8:1:1::9", home: home, homeDNS: "2001:db8:1:1::1", expectedDNS: vpnDNS, want: dnsLeak},
		{name: "IPv6 resolver of another network", cond: on, ip: vpn, resolver: "2001:db8:1:2::9", home: home, homeDNS: "2001:db8:1:1::1", expectedDNS: vpnDNS, want: inconclusive},
		{name: "no address while connected", cond: on, resolver: vpnDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive, shown: vpnDNS},

		{name: "a resolver equal to the home address is a leak", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "also for a file with a public DNS", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, shared: true, want: dnsLeak},
		{name: "the home resolver is a leak", cond: on, ip: vpn, resolver: homeDNS, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "a resolver in the home resolver's network is a leak", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: dnsLeak},
		{name: "a leak without the expected answer", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, want: dnsLeak},
		{name: "inconclusive for a file with a public DNS", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, shared: true, want: inconclusive},
		{name: "a resolver seen from both the tunnel and home proves nothing", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: near, want: inconclusive},
		{name: "the same for a file with a public DNS", cond: on, ip: vpn, resolver: near, home: home, homeDNS: homeDNS, expectedDNS: near, shared: true, want: inconclusive},
		{name: "the same, home address unknown", cond: on, ip: vpn, resolver: near, homeDNS: homeDNS, expectedDNS: near, want: inconclusive},
		{name: "the home address is a leak even as the tunnel's answer", cond: on, ip: vpn, resolver: home, home: home, homeDNS: homeDNS, expectedDNS: home, want: dnsLeak},
		{name: "a missing resolver answer is never no leak", cond: on, ip: vpn, lookups: true, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},
		{name: "a missing home resolver is never no leak", cond: on, ip: vpn, resolver: vpnDNS, home: home, expectedDNS: vpnDNS, want: inconclusive},
		{name: "a missing expected answer is never no leak", cond: on, ip: vpn, resolver: vpn, home: home, homeDNS: homeDNS, want: inconclusive},
		{name: "an unknown resolver is never no leak", cond: on, ip: vpn, resolver: other, home: home, homeDNS: homeDNS, expectedDNS: vpnDNS, want: inconclusive},

		{name: "cut off by the kill switch", cond: cut, home: home, homeDNS: homeDNS, want: cutOff},
		{name: "cut off, home resolver unknown", cond: cut, home: home, want: cutOff},
		{name: "cut off, home address unknown", cond: cut, want: inconclusive},
		{name: "cut off, but lookups work", cond: cut, lookups: true, home: home, homeDNS: homeDNS, want: inconclusive},
		{name: "cut off, but DNS uses the home resolver", cond: cut, resolver: near, home: home, homeDNS: homeDNS, want: dnsLeak},
		{name: "no tunnel, no kill switch, no answer", cond: off, home: home, want: inconclusive},
		{name: "no tunnel, no kill switch, home address", cond: off, ip: home, home: home, lookups: true, want: leak},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := LeakResult{IP: c.ip, IPv6: c.ipv6, DNS: c.lookups || c.resolver != ""}
			r.judge(leakAnswers{leakConditions: c.cond, homeIP: parseAddr(c.home), homeResolver: parseAddr(c.homeDNS),
				expected: parseAddr(c.expectedDNS), vpnIP: parseAddr(vpn), sharedDNS: c.shared}, parseAddr(c.resolver))
			got := leak
			switch {
			case (r.NoLeak || r.Blocked) && (r.Inconclusive || r.DNSLeak || r.HomeIP) || r.NoLeak && r.Blocked:
				got = "contradiction"
			case r.Blocked:
				got = cutOff
			case r.NoLeak:
				got = noLeak
			case r.Inconclusive:
				got = inconclusive
			case r.DNSLeak:
				got = dnsLeak
			}
			if got != c.want || r.Resolver != c.shown {
				t.Errorf("%s, resolver %q; want %s, %q", got, r.Resolver, c.want, c.shown)
			}
			if (r.Cause != "") != (c.ipv6 && c.want == inconclusive) {
				t.Errorf("cause %q", r.Cause)
			}
		})
	}
}

func TestTheClientSubnetRecordIsIgnored(t *testing.T) {
	for _, c := range []struct {
		name    string
		records []string
		want    string
	}{
		{"client subnet first", []string{"edns0-client-subnet 192.0.2.0/24", "203.0.113.17"}, "203.0.113.17"},
		{"client subnet alone", []string{"edns0-client-subnet 192.0.2.0/24"}, ""},
		{"network, name and empty record", []string{"192.0.2.0/24", "example.com", ""}, ""},
		{"IPv6 resolver", []string{"2001:db8::1"}, "2001:db8::1"},
		{"no record", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := addrString(resolverIn(c.records)); got != c.want {
				t.Errorf("resolver %q, want %q", got, c.want)
			}
		})
	}
}

func TestAResolverThatDoesNotAnswerIsGivenUpAfterItsOwnTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		got := seenResolver(context.Background(), func(ctx context.Context, name string) ([]string, error) {
			if name != resolverName {
				t.Errorf("asked %q", name)
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if got.IsValid() || time.Since(start) != resolverTimeout {
			t.Errorf("resolver %v after %v", got, time.Since(start))
		}
	})
}

func TestOnlyADNSReachableWithoutTheTunnelIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"1.1.1.1": true, "10.2.0.1": false, "172.16.0.1": false, "192.168.1.1": false, "100.64.0.7": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}

func TestThePublicIPCheckLeavesNoConnectionOpen(t *testing.T) {
	var mu sync.Mutex
	opened, open := 0, map[net.Conn]bool{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"ip":"198.51.100.1"}`))
	}))
	srv.Config.ConnState = func(c net.Conn, state http.ConnState) {
		mu.Lock()
		defer mu.Unlock()
		switch state {
		case http.StateNew:
			opened++
			open[c] = true
		case http.StateClosed:
			delete(open, c)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	for range 3 {
		resp, err := publicIPClient(new(net.Dialer)).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		var ins struct{ IP string }
		if err := json.NewDecoder(resp.Body).Decode(&ins); err != nil || ins.IP != testVPN {
			t.Fatalf("answer %+v, %v", ins, err)
		}
		resp.Body.Close()
	}
	// The server sees the end of a connection a little after the client.
	left := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(open)
	}
	for end := time.Now().Add(3 * time.Second); left() > 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if n := left(); n != 0 || opened != 3 {
		t.Errorf("%d connections opened, %d still open", opened, n)
	}
}
