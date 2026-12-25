package appvpn

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What a VPN server, or someone in its place, can do to the NAS through a tunnel
// that is connected, for both kinds of tunnel.

// serverTunnels start a server and return the interface where it sends what is
// for the NAS, with settings whose DNS is the address of the tunnel first.
var serverTunnels = map[string]func(l lab, routes ...string) (link string, cfg Config){
	"WireGuard": func(l lab, _ ...string) (string, Config) {
		cfg := l.wireGuardFileAtHome()
		cfg.Conf = strings.Replace(cfg.Conf, "DNS = ", "DNS = "+tunnelIP4+", ", 1)
		return wgServerIf, cfg
	},
	"OpenVPN": func(l lab, routes ...string) (string, Config) {
		s := l.openVPNAtHome(protoUDP, "")
		more := "push-reset\npush \"topology subnet\"\npush \"dhcp-option DNS " + tunnelIP4 + "\"\npush \"dhcp-option DNS 10.2.0.1\"\npush \"ping 1\"\n"
		for _, r := range routes {
			if a := netip.MustParseAddr(r); a.Is4() {
				more += "iroute " + r + " 255.255.255.255\n"
			} else {
				more += "iroute-ipv6 " + r + "/128\n"
			}
		}
		s.gives(tunnelIP4, more)
		return ovpnServerIf, s.config()
	},
}

func tunnelManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	m := openVPNManager(t, cfg)
	locked(m, func() { m.providers[ProviderWireGuard] = wireGuardFile{resolver: net.DefaultResolver} })
	return m
}

// A program of the NAS that answers DNS on every address, as a resolver does,
// would ask by the home connection: the one of the tunnel must be asked.
func TestNetnsTheDNSOfTheAppIsNotGivenToTheNASWhateverTheServerSays(t *testing.T) {
	for name, serve := range serverTunnels {
		for _, killSwitch := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, kill switch %v", name, killSwitch), func(t *testing.T) {
				l := newLab(t)
				_, cfg := serve(l)
				cfg.KillSwitch = killSwitch
				nas := helper("serve", nil, 0, "nas")
				out, err := nas.StdoutPipe()
				if err = errors.Join(err, nas.Start()); err != nil {
					t.Fatal(err)
				}
				defer func() { nas.Process.Kill(); nas.Wait() }()
				out.Read(make([]byte, 16))
				m := tunnelManager(t, cfg)
				connectNow(t, "connect", m)
				defer m.Stop()
				within(t, "a resolver on the tunnel's address", 2*time.Second, func() bool {
					out, _ := helper("ask", nil, otherUID, "udp4", tunnelIP4+":53").Output()
					return string(out) == "nas"
				})
				for _, network := range []string{"udp4", "tcp4"} {
					l.expect("connected", appUID, network, "9.9.9.9:53", "tunnel")
				}
				if dns := m.View().Status.DNS; dns != "10.2.0.1" {
					t.Errorf("DNS %s", dns)
				}
			})
		}
	}
}

// received is what came by the tunnel (/sys is not the one of this namespace).
func (l lab) received() string {
	return l.sh("ip -s link show dev appvpn0 | sed -n '/RX:/{n;p}'")
}

func TestNetnsAVPNServerCannotEnterAConnectionOfTheNASWithItsHomeNetwork(t *testing.T) {
	const nas4, router4, nas6 = "192.168.1.2", "192.168.1.1", "2001:db8:1::2"
	for name, serve := range serverTunnels {
		t.Run(name, func(t *testing.T) {
			l := newLab(t)
			// As on a machine that does not check the source by itself: Docker and
			// Tailscale ask for that.
			l.sh("for i in all default; do echo 0 > /proc/sys/net/ipv4/conf/$i/rp_filter; done")
			link, cfg := serve(l, nas4, nas6)
			m := tunnelManager(t, cfg)
			connectNow(t, "connect", m)
			defer m.Stop()
			in := []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}
			l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip addr add %s/32 dev lo; ip route add %s dev %s; "+
				"echo 0 > /proc/sys/net/ipv6/conf/%[4]s/disable_ipv6; ip -6 addr add %[5]s/128 dev lo nodad; ip -6 route add %[6]s dev %[4]s'",
				l.provider, router4, nas4, link, router6, nas6))

			for _, c := range []struct{ nas, router string }{{nas4 + ":40404", router4 + ":80"}, {"[" + nas6 + "]:40406", "[" + router6 + "]:80"}} {
				local, _ := net.ResolveUDPAddr("udp", c.nas)
				remote, _ := net.ResolveUDPAddr("udp", c.router)
				conn, err := net.DialUDP("udp", local, remote)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				got := func() string {
					conn.SetReadDeadline(time.Now().Add(700 * time.Millisecond))
					b := make([]byte, 64)
					n, _ := conn.Read(b)
					return string(b[:n])
				}
				conn.Write([]byte("?"))
				if four := local.IP.To4() != nil; got() != "home" && four {
					t.Fatal("the router does not answer: no connection to enter")
				}
				send := func() {
					t.Helper()
					if out, err := helper("forge", in, 0, c.router, c.nas).Output(); err != nil {
						t.Fatalf("%v: %s", err, out)
					}
				}
				before := l.received()
				send()
				if s := got(); s != "" {
					t.Errorf("%s got %q from the VPN server", c.nas, s)
				}
				if local.IP.To4() == nil {
					if name == "OpenVPN" && l.received() == before {
						t.Error("nothing came by the tunnel: this proves nothing")
					}
					continue
				}
				// Without the chain, it does get in.
				l.sh("iptables -w 5 -t mangle -F APPVPN_DST")
				send()
				if s := got(); s != "forged" {
					t.Errorf("without the rule, %s got %q: this proves nothing", c.nas, s)
				}
				l.apply(true, "10.2.0.1", appUID)
			}

			for _, network := range []string{"udp4", "tcp4"} {
				l.expect("the answers to the app", appUID, network, "1.1.1.1:80", "tunnel")
				l.expect("the answers to the app", appUID, network, "192.168.1.1:53", "tunnel")
				l.expect("the answers to the app", appUID, network, "127.0.0.53:53", "tunnel")
				l.expect("another user", otherUID, network, "192.168.1.1:80", "home")
			}
		})
	}
}

func TestNetnsTheRuleForWhatEntersGoesWithTheTunnel(t *testing.T) {
	l, _ := guardedLab(t)
	const show = "iptables -w 5 -t mangle -S PREROUTING; iptables -w 5 -t mangle -S APPVPN_DST"
	rules := l.sh(show)
	for _, want := range []string{"-A PREROUTING -j APPVPN_DST", "-A APPVPN_DST ! -d " + tunnelIP4 + "/32 -j DROP", "-A APPVPN_DST -m conntrack --ctstate RELATED,ESTABLISHED --ctdir REPLY -j RETURN", "-A APPVPN_DST -j DROP"} {
		if strings.Count(rules, want+"\n") != 1 {
			t.Errorf("no %q:\n%s", want, rules)
		}
	}
	if err := applyRulesFor(firewallRules{uids: []int{appUID}, killSwitch: true}, netip.Addr{}, errors.New("unreadable")); err == nil {
		t.Error("no error")
	}
	if got := l.sh(show); got != rules {
		t.Errorf("the address could not be read, and the rules changed:\n%s", got)
	}
	tunnelDown()
	// An older version that comes after does not know this chain.
	if got := l.sh(show); strings.Contains(got, "-A APPVPN_DST") {
		t.Errorf("left after the tunnel:\n%s", got)
	}
	if err := Cleanup(""); err != nil {
		t.Error(err)
	}
	if got := l.sh("iptables-save"); strings.Contains(got, "APPVPN") {
		t.Errorf("left after the cleanup:\n%s", got)
	}
}
