package appvpn

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// listenOn answers its name on addresses written as "udp4/0.0.0.0:47047".
func listenOn(name string, addrs []string) {
	for _, a := range addrs {
		network, addr, _ := strings.Cut(a, "/")
		if network == "udp4" {
			pc, err := net.ListenPacket(network, addr)
			if err != nil {
				panic(err)
			}
			go func() {
				for buf := make([]byte, 64); ; {
					if _, from, err := pc.ReadFrom(buf); err == nil {
						pc.WriteTo([]byte(name), from)
					}
				}
			}()
			continue
		}
		l, err := net.Listen(network, addr)
		if err != nil {
			panic(err)
		}
		go func() {
			for {
				if c, err := l.Accept(); err == nil {
					c.Write([]byte(name))
					c.Close()
				}
			}
		}()
	}
	fmt.Println("ready")
	select {}
}

// sendACK sends one TCP packet that opens no connection and belongs to none.
func sendACK(from, to string) {
	src, dst := netip.MustParseAddrPort(from), netip.MustParseAddrPort(to)
	c, err := net.DialIP("ip4:tcp", &net.IPAddr{IP: src.Addr().AsSlice()}, &net.IPAddr{IP: dst.Addr().AsSlice()})
	if err != nil {
		panic(err)
	}
	defer c.Close()
	b := make([]byte, 20)
	binary.BigEndian.PutUint16(b[0:], src.Port())
	binary.BigEndian.PutUint16(b[2:], dst.Port())
	binary.BigEndian.PutUint32(b[4:], 1000)
	binary.BigEndian.PutUint32(b[8:], 2000)
	b[12], b[13] = 5<<4, 0x10 // no option, ACK
	binary.BigEndian.PutUint16(b[14:], 1024)
	sum := uint32(6 + len(b)) // the pseudo header
	for _, part := range [][]byte{src.Addr().AsSlice(), dst.Addr().AsSlice(), b} {
		for i := 0; i < len(part); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(part[i:]))
		}
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(b[16:], ^uint16(sum))
	if _, err := c.Write(b); err != nil {
		panic(err)
	}
}

// relay leads a port of this namespace to the test's own server, by a socket file.
func relay(addr, file string) {
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		panic(err)
	}
	fmt.Println("ready")
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer c.Close()
			s, err := net.Dial("unix", file)
			if err != nil {
				return
			}
			defer s.Close()
			go io.Copy(s, c)
			io.Copy(c, s)
		}()
	}
}

// program starts a helper that says when it is ready, and returns what ends it.
func (l lab) program(mode string, prefix []string, uid int, args ...string) (stop func()) {
	l.t.Helper()
	cmd := helper(mode, prefix, uid, args...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		l.t.Fatal(err)
	}
	ended := false
	stop = func() {
		if !ended {
			ended = true
			cmd.Process.Kill()
			cmd.Wait()
		}
	}
	l.t.Cleanup(stop)
	if _, err := out.Read(make([]byte, 16)); err != nil {
		l.t.Fatalf("%s %v: %v", mode, args, err)
	}
	return stop
}

// fromTunnel, on the VPN's side of the tunnel, asks an address of the NAS.
func (l lab) fromTunnel(network, addr, source string) string {
	l.t.Helper()
	mode, args := "ask", []string{network, addr}
	if source != "" {
		mode, args = "askfrom", append(args, source)
	}
	out, err := helper(mode, []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}, 0, args...).Output()
	if err != nil {
		l.t.Fatalf("helper: %v", err)
	}
	return string(out)
}

func (l lab) applyOpen(killSwitch bool, open openPort) {
	l.t.Helper()
	fr := firewallRules{uids: []int{appUID}, dns: netip.MustParseAddr("10.2.0.1"), killSwitch: killSwitch, blockIPv6: killSwitch, open: open}
	if err := applyRules(fr); err != nil {
		l.t.Fatal(err)
	}
}

// Another program may put a rule that accepts before ours, at any time.
func TestNetnsWhatEntersIsDroppedBeforeAnyOtherRuleCanAcceptIt(t *testing.T) {
	l := newLab(t)
	l.tunnelUp()
	l.sh("echo 1 > /proc/sys/net/ipv4/ip_forward")
	const port, published = 41641, 8081
	for _, open := range []openPort{{}, {port: 47047, tcp: true, udp: true}} {
		l.applyOpen(true, open)
		// An open port of the NAS, and one that leads to another machine.
		accept := []string{"INPUT -i appvpn0 -p udp --dport 41641 -j ACCEPT", "FORWARD -i appvpn0 -p udp -d 192.168.1.1 --dport 80 -j ACCEPT"}
		for _, rule := range accept {
			l.sh("iptables -w 5 -I " + rule)
		}
		const redirect = "PREROUTING -p udp --dport 8081 -j DNAT --to-destination 192.168.1.1:80"
		l.sh("iptables -w 5 -t nat -I " + redirect)
		accepted := func() (n [2]int) {
			for i, chain := range []string{"INPUT", "FORWARD"} {
				n[i], _ = strconv.Atoi(strings.Fields(l.sh("iptables -w 5 -nvxL " + chain + " 1"))[0])
			}
			return n
		}
		send := func() {
			for _, p := range []int{port, published} {
				l.fromTunnel("udp4", fmt.Sprintf("%s:%d", tunnelIP4, p), "")
			}
		}
		send()
		if n := accepted(); n != [2]int{} {
			t.Errorf("port %d: %v packets accepted by the rules of another program", open.port, n)
		}
		l.sh("iptables -w 5 -t mangle -F APPVPN_DST; ip route flush cache; conntrack -F 2>/dev/null || true")
		send()
		if n := accepted(); n[0] == 0 || n[1] == 0 {
			t.Errorf("port %d: %v packets without the chain: this proves nothing", open.port, n)
		}
		for _, rule := range accept {
			l.sh("iptables -w 5 -D " + rule)
		}
		l.sh("iptables -w 5 -t nat -D " + redirect)
	}
}

const (
	labPort   = 47047
	labPort2  = 47048
	otherSide = "1.1.1.1" // someone on the internet, who comes by the VPN
)

// portForwardingLab is a manager connected to a fake PIA by a real tunnel. The
// server that gives the port is only there through the tunnel.
func portForwardingLab(t *testing.T, change func(*Config)) (lab, *Manager, *fakePIA) {
	l := newLab(t)
	f, p := newFakePIA(t)
	p.networks, p.portPort = readOwnNetworks, piaPortPort
	place := piaPlace("France", "FR", false, "paris1")
	place["port_forward"] = true
	f.regions = []map[string]any{place}
	f.serveKeys(l, 51994)
	accept := f.addKey
	f.addKey = func(q piaRequest) (int, string) {
		code, body := accept(q)
		return code, strings.Replace(body, `{`, `{"server_vip":"`+piaDNS+`",`, 1)
	}
	f.forward = []uint16{labPort, labPort2}
	file := filepath.Join(t.TempDir(), "s")
	socket, err := net.Listen("unix", file)
	if err != nil {
		t.Fatal(err)
	}
	ports := &http.Server{Handler: f, TLSConfig: f.TLS, ErrorLog: f.Config.ErrorLog}
	go ports.ServeTLS(socket, "", "")
	t.Cleanup(func() { ports.Close() })
	l.program("relay", []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}, 0, fmt.Sprintf("0.0.0.0:%d", piaPortPort), file)

	cfg := oneApp()
	cfg.Provider, cfg.Token = ProviderPIA, ""
	cfg.Username, cfg.Password = piaUser.Username, piaUser.Password
	cfg.PortForward = true
	if change != nil {
		change(&cfg)
	}
	m, _ := fakeManager(t, cfg)
	m.net = newKernel()
	locked(m, func() { m.providers[ProviderPIA] = p })
	// What must never happen, counted: the port or its secrets by the home link.
	l.sh("iptables -w 5 -t mangle -N LAB; iptables -w 5 -t mangle -I POSTROUTING -o home0 -j LAB; " +
		"for p in tcp udp; do for o in --sport --dport; do for n in 19999 47047 47048; do iptables -w 5 -t mangle -A LAB -p $p $o $n; done; done; done")
	t.Cleanup(func() {
		l.sh("iptables -w 5 -t mangle -D POSTROUTING -o home0 -j LAB; iptables -w 5 -t mangle -F LAB; iptables -w 5 -t mangle -X LAB")
	})
	return l, m, f
}

// atHome is how many packets of these ports left by the home link.
func (l lab) atHome() (n int) {
	l.t.Helper()
	for line := range strings.SplitSeq(l.sh("iptables -w 5 -t mangle -nvxL LAB | tail -n +3"), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			packets, _ := strconv.Atoi(f[0])
			n += packets
		}
	}
	return n
}

// sampled connects if needed, and runs the monitor's sample until its requests ended.
func sampled(t *testing.T, m *Manager) *PortView {
	t.Helper()
	if m.View().Status.State != StateConnected {
		m.connect()
		m.wg.Wait()
		expectState(t, "connect", m, StateConnected)
	}
	for range 2 { // the answer comes after the first one
		m.tick(time.Now(), false)
		m.wg.Wait()
	}
	return m.View().PortForward
}

// entering checks what someone reaches on the tunnel's address.
func (l lab) entering(when, tcp, udp string) {
	l.t.Helper()
	for network, want := range map[string]string{"tcp4": tcp, "udp4": udp} {
		if got := l.fromTunnel(network, fmt.Sprintf("%s:%d", tunnelIP4, labPort), otherSide); got != want {
			l.t.Errorf("%s: %s gets %q, want %q", when, network, got, want)
		}
	}
}

func TestNetnsTheForwardedPortReachesTheAppAndItsAnswersLeaveByTheTunnel(t *testing.T) {
	for _, killSwitch := range []bool{true, false} {
		for _, listen := range []string{"0.0.0.0", tunnelIP4} {
			t.Run(fmt.Sprintf("kill switch %v, listens on %s", killSwitch, listen), func(t *testing.T) {
				l, m, f := portForwardingLab(t, func(c *Config) { c.KillSwitch = killSwitch })
				defer m.Stop()
				if v := sampled(t, m); v.State != portActive || v.Port != labPort {
					t.Fatalf("%+v", v)
				}
				l.entering("nobody listens", "blocked", "blocked")
				at := fmt.Sprintf("%s:%d", listen, labPort)
				l.program("listen", nil, appUID, "app", "tcp4/"+at, "udp4/"+at, "tcp4/0.0.0.0:9090", "udp4/0.0.0.0:9090")
				l.program("listen", nil, 0, "root", "tcp4/0.0.0.0:5666", "udp4/0.0.0.0:5666")
				if v := sampled(t, m); v.App == "" {
					t.Errorf("no app: %+v", v)
				}
				for _, strict := range []int{0, 1, 2} {
					l.sh(fmt.Sprintf("for i in all default appvpn0 home0; do echo %d > /proc/sys/net/ipv4/conf/$i/rp_filter; done", strict))
					l.entering(fmt.Sprintf("open, rp_filter %d", strict), "app", "app")
				}
				for _, network := range []string{"tcp4", "udp4"} {
					for _, port := range []int{9090, 5666, labPort2} {
						if got := l.fromTunnel(network, fmt.Sprintf("%s:%d", tunnelIP4, port), otherSide); got != "blocked" {
							t.Errorf("%s port %d: %q", network, port, got)
						}
					}
					// An address of a home network: the app would answer it at home.
					if got := l.fromTunnel(network, fmt.Sprintf("%s:%d", tunnelIP4, labPort), piaDNS); got != "blocked" {
						t.Errorf("%s from a private address: %q", network, got)
					}
					l.expect("the app's own traffic", appUID, network, "1.1.1.1:80", "tunnel")
				}
				if n := l.atHome(); n != 0 {
					t.Errorf("%d packets by the home link", n)
				}
				if n := f.count("/bindPort"); n != 1 {
					t.Errorf("bound %d times", n)
				}
			})
		}
	}
}

func TestNetnsThePortClosesWhenAnotherProgramListensOnIt(t *testing.T) {
	l, m, _ := portForwardingLab(t, nil)
	defer m.Stop()
	at := fmt.Sprintf("0.0.0.0:%d", labPort)
	sampled(t, m)
	stop := l.program("listen", nil, appUID, "app", "tcp4/"+at)
	sampled(t, m)
	l.entering("TCP alone", "app", "blocked")
	end := l.program("listen", nil, otherUID, "other", "udp4/"+at)
	if v := sampled(t, m); !v.Taken || v.App != "" {
		t.Errorf("another program: %+v", v)
	}
	l.entering("another program with UDP", "blocked", "blocked")
	end()
	sampled(t, m)
	l.entering("the app alone again", "app", "blocked")
	stop()
	l.program("listen", nil, 0, "root", "tcp4/"+at, "udp4/"+at)
	sampled(t, m)
	l.entering("a program of the NAS instead of the app", "blocked", "blocked")
}

func TestNetnsAPortThatTheNASUsesIsRefusedAndTheNextOneIsTaken(t *testing.T) {
	l, m, f := portForwardingLab(t, nil)
	defer m.Stop()
	f.forward = []uint16{80, 5666, labPort}
	l.program("listen", nil, 0, "root", "tcp4/127.0.0.1:5666")
	if v := sampled(t, m); v.Port != labPort || f.granted != 3 {
		t.Errorf("%+v, asked %d times", v, f.granted)
	}
}

func TestNetnsNothingOfThePortStaysOnceItIsClosed(t *testing.T) {
	ports := func(l lab) string {
		return l.sh("iptables-save | grep -E '^-A APPVPN.*ctorigdstport' || true")
	}
	at := fmt.Sprintf("0.0.0.0:%d", labPort)
	for name, c := range map[string]struct {
		end   func(l lab, m *Manager, d *daemon)
		rules bool // the others stay
	}{
		"switch off": {func(l lab, m *Manager, _ *daemon) {
			if err := m.SetPortForward(false); err != nil {
				l.t.Error(err)
			}
		}, true},
		"sign-out": {func(l lab, m *Manager, _ *daemon) {
			if err := m.SignOut(); err != nil {
				l.t.Error(err)
			}
		}, false},
		"stop":                    {func(_ lab, m *Manager, _ *daemon) { m.Stop() }, true},
		"crash, then -down":       {func(_ lab, _ *Manager, d *daemon) { d.run("-down") }, true},
		"crash, then -cleanup":    {func(_ lab, _ *Manager, d *daemon) { d.run("-cleanup") }, false},
		"crash, then a new start": {func(_ lab, _ *Manager, d *daemon) { d.start() }, true},
		"another tunnel": {func(l lab, m *Manager, _ *daemon) {
			if err := m.Reconnect(context.Background()); err != nil {
				l.t.Error(err)
			}
			m.wg.Wait()
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			l, m, f := portForwardingLab(t, nil)
			l.program("listen", nil, appUID, "app", "tcp4/"+at, "udp4/"+at)
			sampled(t, m)
			l.entering("open", "app", "app")
			if n := strings.Count(ports(l), "\n"); n != 4 {
				t.Fatalf("%d rules for the port", n)
			}
			// A connection opened by this port, that goes on.
			flow := func() string { return l.fromTunnel("udp4", tunnelIP4+":"+strconv.Itoa(labPort), otherSide+":5555") }
			if got := flow(); got != "app" {
				t.Fatalf("connection: %q", got)
			}
			d := l.daemon("/usr/sbin:/usr/bin:/sbin:/bin", m.config())
			c.end(l, m, d)
			if left := ports(l); left != "" {
				t.Errorf("left:\n%s", left)
			}
			if got := strings.Contains(l.sh("iptables-save"), "APPVPN"); got != c.rules {
				t.Errorf("rules in place: %v", got)
			}
			if tunnelIndex() != 0 { // the same peer has no route any more otherwise
				l.entering("closed", "blocked", "blocked")
				if got := flow(); got != "blocked" {
					t.Errorf("the connection goes on: %q", got)
				}
			}
			if name == "another tunnel" {
				if v := sampled(t, m); v.Port != labPort || f.granted != 1 {
					t.Errorf("%+v, %d ports asked", v, f.granted)
				}
				l.entering("opened again", "app", "app")
			}
		})
	}
}

func TestNetnsWithTheSettingOffThePortForwardingChangesNothing(t *testing.T) {
	l, m, f := portForwardingLab(t, func(c *Config) { c.PortForward = false })
	defer m.Stop()
	at := fmt.Sprintf("0.0.0.0:%d", labPort)
	l.program("listen", nil, appUID, "app", "tcp4/"+at, "udp4/"+at)
	if v := sampled(t, m); v.State != portOff {
		t.Errorf("%+v", v)
	}
	l.entering("off", "blocked", "blocked")
	if n := f.count("/getSignature") + f.count("/bindPort"); n != 0 || strings.Contains(l.sh("iptables-save"), "ctorigdstport") {
		t.Errorf("%d requests, or a rule", n)
	}
}

// Without the kill switch, a socket that only has our mark uses the home
// connection when there is no tunnel. The token must not leave that way.
func TestNetnsTheSecretsOfThePortNeverUseTheHomeConnection(t *testing.T) {
	l, m, f := portForwardingLab(t, func(c *Config) { c.KillSwitch = false })
	defer m.Stop()
	sampled(t, m)
	p := m.providers[ProviderPIA].(*pia)
	payload := base64.StdEncoding.EncodeToString([]byte(`{"token":"canary","port":47047}`))
	tc := TunnelConfig{Server: "paris1", PortVia: netip.MustParseAddr("1.1.1.1")}
	ask := func(dialer *net.Dialer) error {
		ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
		defer cancel()
		_, _, err := p.forwardPort(ctx, piaUser, tc, portClaim{payload, "x"}, dialer, anyPort)
		return err
	}
	l.sh("ip link del appvpn0")
	before := f.count("/bindPort")
	if err := ask(m.ports.dial); err == nil || l.atHome() != 0 || f.count("/bindPort") != before {
		t.Errorf("%v, %d packets by the home link", err, l.atHome())
	}
	if ask(tunnelDialer()); l.atHome() == 0 {
		t.Error("no packet without the bound socket: this proves nothing")
	}
}

func TestNetnsQBittorrentGetsThePortOnlyWhenItsProgramIsAChosenApp(t *testing.T) {
	l, m, _ := portForwardingLab(t, func(c *Config) { c.QBittorrent = true })
	defer m.Stop()
	sampled(t, m)
	for _, c := range []struct {
		when string
		user int
		want string
	}{{"another app", otherUID, qbtNotChosen}, {"the system", 0, qbtNotChosen}, {"the app", appUID, qbtSet}} {
		stop := l.program("qbittorrent", nil, c.user, defaultQBittorrent)
		m.tick(time.Now().Add(qbtRetry+time.Second), false)
		m.wg.Wait()
		if v := m.View().PortForward.QBittorrent; v.State != c.want {
			t.Errorf("%s: %+v, want %s", c.when, v, c.want)
		}
		stop()
	}
}

// openLab is a tunnel with the port open, without the manager.
func openLab(t *testing.T) lab {
	l := newLab(t)
	l.tunnelUp()
	at := fmt.Sprintf("0.0.0.0:%d", labPort)
	l.program("listen", nil, appUID, "app", "tcp4/"+at, "udp4/"+at)
	l.program("listen", nil, appUID, "page", "tcp4/0.0.0.0:8080", "udp4/0.0.0.0:8080")
	l.program("listen", nil, 0, "root", "tcp4/0.0.0.0:5666", "udp4/0.0.0.0:5666")
	l.applyOpen(true, openPort{port: labPort, tcp: true, udp: true})
	l.entering("open", "app", "app")
	return l
}

// letIn is how many packets APPVPN_IN has let in for the port.
func (l lab) letIn() int {
	l.t.Helper()
	n, _ := strconv.Atoi(strings.TrimSpace(l.sh("iptables -w 5 -nvxL APPVPN_IN | awk '/ctorigdstport/ {n += $1} END {print n + 0}'")))
	return n
}

func TestNetnsThePortLeadsToNoOtherOneWhateverTheNATOfAnotherProgram(t *testing.T) {
	l := openLab(t)
	home := strings.TrimSpace(l.sh("ip -4 -o addr show home0 | awk '{split($4, a, \"/\"); print a[1]; exit}'"))
	for _, target := range []string{"REDIRECT --to-ports 5666", "REDIRECT --to-ports 8080", "DNAT --to-destination " + home} {
		rules := "for p in tcp udp; do iptables -w 5 -t nat %s PREROUTING -p $p --dport 47047 -j " + target + "; done"
		l.sh(fmt.Sprintf(rules, "-I"))
		before := l.letIn()
		l.entering(target, "blocked", "blocked")
		if n := l.letIn() - before; n != 0 {
			t.Errorf("%s: %d packets let in", target, n)
		}
		l.sh("iptables -w 5 -I APPVPN_IN -i appvpn0 -j RETURN")
		if got := l.fromTunnel("tcp4", fmt.Sprintf("%s:%d", tunnelIP4, labPort), otherSide); got == "blocked" && !strings.HasSuffix(target, "5666") { // root cannot answer by the tunnel
			t.Errorf("%s: blocked without the chain too: this proves nothing", target)
		}
		l.sh("iptables -w 5 -D APPVPN_IN -i appvpn0 -j RETURN")
		l.sh(fmt.Sprintf(rules, "-D"))
	}
	l.entering("without them", "app", "app")
}

func TestNetnsOnlyASYNOpensAConnectionToThePort(t *testing.T) {
	l := openLab(t)
	send := func(source int) (letIn int) {
		before := l.letIn()
		if out, err := helper("ack", []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}, 0,
			fmt.Sprintf("%s:%d", otherSide, source), fmt.Sprintf("%s:%d", tunnelIP4, labPort)).Output(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		time.Sleep(200 * time.Millisecond)
		return l.letIn() - before
	}
	if n := send(6001); n != 0 {
		t.Errorf("%d packets let in", n)
	}
	l.sh("iptables -w 5 -t mangle -D APPVPN_DST -p tcp -m conntrack --ctstate NEW ! --syn -j DROP")
	if n := send(6002); n == 0 {
		t.Error("nothing let in without the rule: this proves nothing")
	}
}

// Each of the two chains must be enough: another program may remove one.
func TestNetnsEachChainAloneEndsTheConnectionsOfAClosedPort(t *testing.T) {
	for name, without := range map[string]string{
		"APPVPN_IN alone":  "iptables -w 5 -t mangle -F APPVPN_DST",
		"APPVPN_DST alone": "iptables -w 5 -F APPVPN_IN",
	} {
		t.Run(name, func(t *testing.T) {
			l := openLab(t)
			flow := func() string {
				return l.fromTunnel("udp4", fmt.Sprintf("%s:%d", tunnelIP4, labPort), otherSide+":5555")
			}
			if got := flow(); got != "app" {
				t.Fatalf("open: %q", got)
			}
			l.applyOpen(true, openPort{})
			l.sh(without)
			if got := flow(); got != "blocked" {
				t.Errorf("closed: %q", got)
			}
			l.sh("iptables -w 5 -F APPVPN_IN; iptables -w 5 -t mangle -F APPVPN_DST")
			if got := flow(); got != "app" {
				t.Errorf("without both: %q, this proves nothing", got)
			}
		})
	}
}
