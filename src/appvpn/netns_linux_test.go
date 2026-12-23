package appvpn

import (
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests load the real rules in an empty network namespace, as root:
//
//	GOOS=linux go test -c -o appvpn.test ./appvpn
//	APPVPN_NETNS=1 unshare -n ./appvpn.test -test.run Netns -test.v
//
// Two more namespaces play the home network and the VPN provider. appvpn0 is
// a veth here, except in the last test: a WireGuard server on the loopback.
const (
	appUID   = 21001
	otherUID = 21002
)

func TestMain(m *testing.M) {
	switch os.Getenv("APPVPN_HELPER") {
	case "serve":
		serveName(os.Args[1])
	case "ask":
		fmt.Print(ask(os.Args[1], os.Args[2]))
	case "flood":
		// Send for the given time; count the answers from home.
		d, _ := time.ParseDuration(os.Args[2])
		conn, err := net.ListenPacket("udp4", ":0")
		if err != nil {
			panic(err)
		}
		counted := make(chan int)
		go func() {
			answers := 0
			for buf := make([]byte, 16); ; {
				n, _, err := conn.ReadFrom(buf)
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					counted <- answers
					return
				}
				if err == nil && string(buf[:n]) == "home" {
					answers++
				}
			}
		}()
		dst, _ := net.ResolveUDPAddr("udp4", os.Args[1])
		sent := 0
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(200 * time.Microsecond) {
			conn.WriteTo([]byte("x"), dst)
			sent++
		}
		conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		answers := <-counted
		fmt.Print(sent > 100, answers)
	default:
		os.Exit(m.Run())
	}
}

// serveName answers its name on UDP and TCP, ports 53, 80 and 853, of every
// address of the namespace. One socket per address: a UDP answer must come
// from the address asked.
func serveName(name string) {
	fmt.Println("ready")
	for served := map[string]bool{}; ; time.Sleep(20 * time.Millisecond) {
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			ip := a.(*net.IPNet).IP
			if ip.To4() == nil || served[ip.String()] {
				continue
			}
			served[ip.String()] = true
			for _, port := range []string{"53", "80", "853"} {
				serveAddr(name, net.JoinHostPort(ip.String(), port))
			}
		}
	}
}

func serveAddr(name, addr string) {
	pc, err := net.ListenPacket("udp4", addr)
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
	l, err := net.Listen("tcp4", addr)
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

// ask returns the name of the server reached, or "blocked".
func ask(network, addr string) string {
	conn, err := net.DialTimeout(network, addr, 700*time.Millisecond)
	if err != nil {
		return "blocked"
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(700 * time.Millisecond))
	if strings.HasPrefix(network, "udp") {
		conn.Write([]byte("?"))
	}
	buf := make([]byte, 16)
	n, err := conn.Read(buf)
	if err != nil {
		return "blocked"
	}
	return string(buf[:n])
}

// helper prepares this test binary as a helper process.
func helper(mode string, prefix []string, uid int, args ...string) *exec.Cmd {
	argv := append(append(append([]string{}, prefix...), "/proc/self/exe"), args...)
	if len(prefix) > 0 {
		self, _ := os.Executable()
		argv[len(prefix)] = self
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "APPVPN_HELPER="+mode)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL,
		Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid)}}
	return cmd
}

// flood sends packets as uid in the background; its result is "true 0" when
// enough were sent and the home network answered none.
func flood(uid int, addr, duration string) chan string {
	cmd, done := helper("flood", nil, uid, addr, duration), make(chan string, 1)
	go func() { out, _ := cmd.Output(); done <- string(out) }()
	return done
}

type lab struct {
	t        *testing.T
	provider int // pid in the provider's namespace
}

func (l lab) sh(command string) string {
	l.t.Helper()
	out, err := exec.Command("sh", "-ec", command).CombinedOutput()
	if err != nil {
		l.t.Fatalf("%s: %v: %s", command, err, out)
	}
	return string(out)
}

// namespace starts a server in its own namespace, linked to us by a veth.
func (l lab) namespace(name, link string) int {
	l.t.Helper()
	cmd := helper("serve", []string{"unshare", "-n"}, 0, name)
	out, err := cmd.StdoutPipe()
	if err != nil {
		l.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if _, err := out.Read(make([]byte, 16)); err != nil {
		l.t.Fatal(err)
	}
	l.link(cmd.Process.Pid, link)
	return cmd.Process.Pid
}

func (l lab) link(pid int, link string) {
	l.t.Helper()
	l.sh(fmt.Sprintf("ip link add %s type veth peer name peer0 netns %d", link, pid))
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip link set lo up; ip link set peer0 up'", pid))
	l.sh("ip link set " + link + " up")
}

func (l lab) tunnelUp() {
	l.t.Helper()
	l.link(l.provider, tunnelIf)
	l.sh("ip addr add 10.5.0.2/32 dev appvpn0; ip route replace default dev appvpn0 table 5180; ip route replace default dev appvpn0 table 5181")
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip addr replace 10.2.0.1/32 dev peer0; ip addr replace 1.1.1.1/32 dev peer0; ip route replace 10.5.0.2 dev peer0'", l.provider))
}

func (l lab) apply(killSwitch bool, dns string, uids ...int) {
	l.t.Helper()
	addr, _ := netip.ParseAddr(dns)
	fr := firewallRules{uids: uids, dns: addr, killSwitch: killSwitch, blockIPv6: killSwitch}
	if err := applyRules(fr); err != nil {
		l.t.Fatal(err)
	}
}

func (l lab) expect(when string, uid int, network, addr, want string) {
	l.t.Helper()
	out, err := helper("ask", nil, uid, network, addr).Output()
	if err != nil {
		l.t.Fatalf("helper: %v", err)
	}
	if string(out) != want {
		l.t.Errorf("%s: uid %d, %s %s: got %q, want %q", when, uid, network, addr, out, want)
	}
}

// route6 checks whether the routing alone lets uid reach an IPv6 address.
func (l lab) route6(when string, uid int, addr string, want bool) {
	l.t.Helper()
	out, err := exec.Command("ip", "-6", "route", "get", addr, "uid", strconv.Itoa(uid)).CombinedOutput()
	if (err == nil) != want {
		l.t.Errorf("%s: uid %d, route to %s: %v, %s", when, uid, addr, err, out)
	}
}

func newLab(t *testing.T) lab {
	if os.Getenv("APPVPN_NETNS") == "" {
		t.Skip("needs root in an empty network namespace, see the top of this file")
	}
	if ifs, _ := net.Interfaces(); os.Getuid() != 0 {
		t.Fatal("not root")
	} else {
		for _, i := range ifs {
			if i.Name != "lo" && i.Flags&net.FlagUp != 0 {
				t.Fatalf("interface %s is up: not an empty namespace, start with unshare -n", i.Name)
			}
		}
	}
	l := lab{t: t}
	l.sh("ip link set lo up")
	home := l.namespace("home", "home0")
	l.sh("ip addr add 192.168.1.2/24 dev home0")
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip addr add 192.168.1.1/24 dev peer0; ip addr add 1.1.1.1/32 dev lo; ip addr add 10.2.0.1/32 dev lo; ip addr add 103.86.96.100/32 dev lo'", home))
	l.sh("ip route add default via 192.168.1.1")
	l.sh("ip -6 addr add 2001:db8:1::2/64 dev home0 nodad; ip -6 route add default via 2001:db8:1::1")
	l.provider = l.namespace("tunnel", "setup0")
	l.sh("ip link del setup0")
	t.Cleanup(func() { Cleanup(); l.sh("ip link del home0") })
	return l
}

func TestNetnsAppsNeverLeaveByTheHomeConnection(t *testing.T) {
	l := newLab(t)
	l.expect("no rules", appUID, "udp4", "1.1.1.1:80", "home")
	l.sh("ip rule add priority 5099 fwmark 0x1/0xff lookup 100")

	l.tunnelUp()
	l.apply(true, "10.2.0.1", appUID, appUID)
	for _, network := range []string{"udp4", "tcp4"} {
		on := "tunnel up"
		l.expect(on, appUID, network, "1.1.1.1:80", "tunnel")
		l.expect(on, appUID, network, "1.1.1.1:53", "tunnel")
		l.expect(on, appUID, network, "192.168.1.1:53", "tunnel")
		l.expect(on, appUID, network, "127.0.0.53:53", "tunnel")
		l.expect(on, appUID, network, "192.168.1.1:80", "home")
		l.expect(on, appUID, network, "192.168.1.1:853", "blocked")
		l.expect(on, otherUID, network, "1.1.1.1:80", "home")
		l.expect(on, otherUID, network, "192.168.1.1:53", "home")
	}

	// Nothing comes in from the tunnel, except answers.
	in, err := net.Listen("tcp4", "0.0.0.0:8080")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	go func() {
		for {
			c, err := in.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("nas"))
			c.Close()
		}
	}()
	incoming := helper("ask", []string{"nsenter", "-t", strconv.Itoa(l.provider), "-n"}, 0, "tcp4", "10.5.0.2:8080")
	if out, _ := incoming.Output(); string(out) != "blocked" {
		t.Errorf("connection from the tunnel: got %q", out)
	}

	const show = "iptables-save | grep APPVPN; ip6tables-save | grep APPVPN; ip rule; ip -6 rule; " +
		"ip route show table 5180; ip route show table 5181; ip -6 route show table 5182"
	before := stripCounters(l.sh(show))
	l.apply(true, "10.2.0.1", appUID)
	if after := stripCounters(l.sh(show)); after != before {
		t.Errorf("applying twice changes the rules:\n%s\nthen:\n%s", before, after)
	}

	l.sh("ip link del appvpn0")
	blocked := func(when string) {
		t.Helper()
		for _, network := range []string{"udp4", "tcp4"} {
			for _, addr := range []string{"1.1.1.1:80", "1.1.1.1:53", "10.2.0.1:53", "192.168.1.1:53", "127.0.0.53:53"} {
				l.expect(when, appUID, network, addr, "blocked")
			}
		}
		l.expect(when, appUID, "udp4", "192.168.1.1:80", "home")
	}
	blocked("tunnel gone, rules of the connection")
	l.apply(true, "", appUID)
	blocked("tunnel gone, rules applied again")

	// While the rules are replaced again and again, nothing gets out. The
	// unreachable routes are removed to test the firewall alone.
	removeBarrier(appsTable)
	removeBarrier(dnsTable)
	app, other := flood(appUID, "1.1.1.1:80", "8s"), flood(otherUID, "1.1.1.1:80", "8s")
	applied := 0
	for out := ""; out == ""; {
		select {
		case out = <-app:
			if out != "true 0" {
				t.Errorf("enough packets sent, answers from home: %s", out)
			}
		default:
			fr := firewallRules{uids: []int{appUID}, killSwitch: true, blockIPv6: true}
			if err := applyFirewall(fr); err != nil {
				t.Fatal(err)
			}
			applied++
		}
	}
	if out := <-other; !strings.HasPrefix(out, "true ") || out == "true 0" {
		t.Errorf("an app without the VPN gets no answer either: %s", out)
	}
	t.Logf("rules replaced %d times under load", applied)
	l.apply(true, "", appUID)

	if err := removeFirewall(); err != nil {
		t.Fatal(err)
	}
	l.expect("unreachable route alone", appUID, "udp4", "1.1.1.1:80", "blocked")
	l.expect("unreachable route alone", appUID, "udp4", "192.168.1.1:53", "blocked")
	l.route6("unreachable route alone", appUID, "2001:db8:ffff::1", false)
	l.route6("unreachable route alone", otherUID, "2001:db8:ffff::1", true)
	for _, local := range []string{"::1", "2001:db8:1::2", "2001:db8:1::1"} {
		l.route6("unreachable route alone", appUID, local, true)
	}

	l.apply(false, "", appUID)
	l.route6("kill switch off", appUID, "2001:db8:ffff::1", true)
	l.expect("kill switch off, tunnel down", appUID, "udp4", "1.1.1.1:80", "home")
	l.expect("kill switch off, tunnel down", appUID, "udp4", "192.168.1.1:53", "home")
	l.tunnelUp()
	l.apply(false, "10.2.0.1", appUID)
	l.expect("kill switch off, tunnel up", appUID, "udp4", "1.1.1.1:80", "tunnel")
	l.expect("kill switch off, tunnel up", appUID, "udp4", "192.168.1.1:53", "tunnel")
	l.expect("kill switch off, tunnel up", appUID, "udp4", "127.0.0.53:53", "tunnel")

	if err := Cleanup(); err != nil {
		t.Error(err)
	}
	if left := l.sh("iptables-save; ip6tables-save; ip rule; ip -6 rule; ip route show table all; ip -6 route show table all"); strings.Contains(left, "APPVPN") || strings.Contains(left, "518") {
		t.Errorf("left after the cleanup:\n%s", left)
	}
	if !strings.Contains(l.sh("ip rule"), "5099:\tfrom all fwmark 0x1/0xff lookup 100") {
		t.Error("the cleanup removed another program's rule")
	}
}

func TestNetnsTheAppsStayBlockedUntilALostRouteIsPutBack(t *testing.T) {
	l := newLab(t)
	l.tunnelUp()
	l.apply(true, "10.2.0.1", appUID)
	routed := func(when string, want bool) {
		t.Helper()
		if got, err := tunnelRouted(); err != nil || got != want {
			t.Errorf("%s: routed %v, err %v", when, got, err)
		}
	}
	expect := func(when, web string) {
		t.Helper()
		l.expect(when, appUID, "tcp4", "1.1.1.1:80", web)
		l.expect(when, appUID, "udp4", "192.168.1.1:53", web)
	}
	routed("tunnel up", true)
	expect("tunnel up", "tunnel")

	l.sh("ip link set appvpn0 down")
	if st, err := readLink(); err != nil || !st.exists || st.up {
		t.Errorf("interface down: %+v, err %v", st, err)
	}
	expect("interface down", "blocked")
	l.sh("ip link set appvpn0 up")
	routed("down then up", false)
	expect("down then up", "blocked")
	l.apply(true, "10.2.0.1", appUID)
	expect("rules applied again", "blocked")

	tc := TunnelConfig{Address: netip.MustParsePrefix("10.5.0.2/32")}
	for range 2 { // the second one finds everything in place
		if err := errors.Join(configureLink(tc), routeTunnel()); err != nil {
			t.Fatal(err)
		}
		routed("repaired", true)
		expect("repaired", "tunnel")
	}
	if routes := l.sh("ip route show table 5180; ip route show table 5181"); strings.Count(routes, "unreachable default") != 2 {
		t.Errorf("the repair touched the blocking routes:\n%s", routes)
	}

	l.sh("ip link del appvpn0")
	if st, err := readTunnel(); err != nil || st.exists {
		t.Errorf("interface gone: %+v, err %v", st, err)
	}
	// Without the kill switch, table 5181 is empty: still an answer, not an error.
	l.apply(false, "", appUID)
	routed("no tunnel, no kill switch", false)
}

// wireGuardServer starts a server on 127.0.0.1:port whose clients come out in
// the provider's namespace, and returns the client's settings.
func (l lab) wireGuardServer(port uint16) TunnelConfig {
	l.t.Helper()
	keys := func() (private, public []byte) {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			l.t.Fatal(err)
		}
		return k.Bytes(), k.PublicKey().Bytes()
	}
	serverKey, serverPub := keys()
	clientKey, clientPub := keys()

	const name = "wgserver"
	if out, err := exec.Command("ip", "link", "add", name, "type", "wireguard").CombinedOutput(); err != nil {
		l.t.Skipf("no WireGuard in this kernel: %s", out)
	}
	c, err := dialGenl()
	if err != nil {
		l.t.Fatal(err)
	}
	defer c.close()
	family, err := c.wgFamily()
	if err != nil {
		l.t.Fatal(err)
	}
	var ip, allowed, peer, peers, d attrs
	ip.u16(wgallowedFamily, syscall.AF_INET)
	ip.add(wgallowedAddr, []byte{0, 0, 0, 0})
	ip.add(wgallowedCidr, []byte{0})
	allowed.nested(0, ip)
	peer.add(wgpeerPublicKey, clientPub)
	peer.nested(wgpeerAllowedIPs, allowed)
	peers.nested(0, peer)
	d.str(wgdeviceIfname, name)
	d.add(wgdevicePrivateKey, serverKey)
	d.u16(6, port) // WGDEVICE_A_LISTEN_PORT
	d.nested(wgdevicePeers, peers)
	if _, err := c.request(family, syscall.NLM_F_ACK, wgCmdSetDevice, d); err != nil {
		l.t.Fatal(err)
	}
	// Its UDP socket stays in our namespace.
	l.sh(fmt.Sprintf("ip link set %s netns %d", name, l.provider))
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip link set lo up; ip link set %s up; ip addr add 10.2.0.1/32 dev %s; ip addr add 1.1.1.1/32 dev %s; ip route add 10.5.0.2 dev %s'",
		l.provider, name, name, name, name))
	return TunnelConfig{PrivateKey: clientKey, PeerKey: serverPub, Server: "test",
		Endpoint: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port),
		Address:  netip.MustParsePrefix("10.5.0.2/32"), DNS: netip.MustParseAddr("10.2.0.1")}
}

// stripCounters removes the packet counters of iptables-save's chain lines.
func stripCounters(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i], _, _ = strings.Cut(line, " [")
	}
	return strings.Join(lines, "\n")
}

func TestNetnsTheManagerRepairsAWireGuardTunnel(t *testing.T) {
	l := newLab(t)
	tc := l.wireGuardServer(51999)
	m, net := fakeManager(t, oneApp()) // appUID
	m.net = kernel{}
	net.servers = []TunnelConfig{tc}
	m.connect()
	m.wg.Wait()
	expectState(t, "connect", m, StateConnected)
	l.expect("connected", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	l.expect("connected", appUID, "udp4", "192.168.1.1:53", "tunnel")

	// samples runs the monitor's check until the state is the wanted one.
	samples := func(when, want string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if m.tick(time.Now(), true) {
				t.Fatalf("%s: reconnects", when)
			}
			if m.View().Status.State == want {
				return
			}
		}
		t.Fatalf("%s: status = %+v, want %s", when, m.View().Status, want)
	}
	for _, c := range []struct{ when, lose string }{
		{"interface down", "ip link set appvpn0 down"},
		{"interface down then up", "ip link set appvpn0 down; ip link set appvpn0 up"},
		{"one route lost", "ip route del default dev appvpn0 table 5180"},
	} {
		samples(c.when+", before", StateConnected)
		l.sh(c.lose)
		l.expect(c.when, appUID, "tcp4", "1.1.1.1:80", "blocked")
		samples(c.when, StateConnecting)
		samples(c.when+", repaired", StateConnected)
		l.expect(c.when+", repaired", appUID, "tcp4", "1.1.1.1:80", "tunnel")
		l.expect(c.when+", repaired", appUID, "udp4", "192.168.1.1:53", "tunnel")
	}
	m.Stop()
	l.expect("stopped", appUID, "tcp4", "1.1.1.1:80", "blocked")
}

func TestNetnsATunnelLostDuringAReconnectionIsSeenWithoutTouchingTheNetwork(t *testing.T) {
	for i, lose := range []string{"ip link del appvpn0", "ip route del default dev appvpn0 table 5180"} {
		t.Run(lose, func(t *testing.T) { lostDuringAReconnection(t, uint16(51996+i), lose) })
	}
}

func lostDuringAReconnection(t *testing.T, port uint16, lose string) {
	l := newLab(t)
	tc := l.wireGuardServer(port)
	m, net := fakeManager(t, oneApp())
	m.net = kernel{}
	net.servers = []TunnelConfig{tc}
	m.connect()
	m.wg.Wait()
	expectState(t, "connect", m, StateConnected)
	release := make(chan struct{})
	m.providers[ProviderNordVPN] = slowProvider{fakeProvider{net}, release}
	network := func() string {
		return stripCounters(l.sh("ip -4 rule; ip -6 rule; ip -4 route show table all; ip -6 route show table all; ip -o link; iptables-save | grep -v '^#'; ip6tables-save | grep -v '^#'"))
	}
	answer := make(chan error, 1)
	go func() { answer <- m.Reconnect() }()
	for ; ; time.Sleep(10 * time.Millisecond) { // the attempt has started
		m.mu.Lock()
		started := m.cancelAttempt != nil
		m.mu.Unlock()
		if started {
			break
		}
	}
	m.tick(time.Now(), false)
	expectState(t, "slow provider", m, StateConnected)

	l.sh(lose)
	before := network()
	for range 20 {
		m.tick(time.Now(), false)
	}
	expectState(t, "tunnel lost", m, StateConnecting)
	expectProtection(t, "tunnel lost", m, protectionConnecting)
	if after := network(); after != before {
		t.Errorf("the check changed the network:\n%s\nbefore:\n%s", after, before)
	}
	l.expect("tunnel lost", appUID, "tcp4", "1.1.1.1:80", "blocked")
	close(release)
	if err := <-answer; err != nil {
		t.Error(err)
	}
	m.wg.Wait()
	expectState(t, "new tunnel", m, StateConnected)
	l.expect("new tunnel", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	m.Stop()
}

func TestNetnsNoPacketLeavesByTheHomeConnectionWhateverHappensToTheTunnel(t *testing.T) {
	l := newLab(t)
	good := l.wireGuardServer(51998)
	silent := good
	silent.Server, silent.Endpoint = "silent", netip.MustParseAddrPort("127.0.0.1:9")
	m, net := fakeManager(t, oneApp())
	m.net = kernel{}
	net.servers = []TunnelConfig{silent}
	connecting := func(when string) {
		t.Helper()
		time.Sleep(300 * time.Millisecond)
		m.tick(time.Now(), true)
		expectState(t, when, m, StateConnecting)
	}
	answer := func(tc TunnelConfig) { net.change(func() { net.servers = []TunnelConfig{tc} }) }

	m.mu.Lock()
	err := m.applyRulesLocked()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	web, dns := flood(appUID, "1.1.1.1:80", "12s"), flood(appUID, "192.168.1.1:53", "12s")
	other := flood(otherUID, "1.1.1.1:80", "12s")
	m.connect()
	connecting("silent server")
	l.sh("ip link set appvpn0 down; ip link set appvpn0 up")
	connecting("interface down and up during the wait")
	m.Reconnect()
	connecting("reconnection during the wait")
	answer(good)
	if err := m.SetLocation(Location{Country: "CH"}); err != nil {
		t.Fatal(err)
	}
	m.wg.Wait()
	expectState(t, "good server", m, StateConnected)
	l.expect("good server", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	l.sh("ip link set appvpn0 down")
	m.tick(time.Now(), true) // repaired
	time.Sleep(200 * time.Millisecond)
	m.tick(time.Now(), true)
	expectState(t, "repaired", m, StateConnected)
	l.sh("ip link del appvpn0")
	if !m.tick(time.Now().Add(stableAfter), false) {
		t.Error("the lost interface is not replaced")
	}
	answer(silent)
	m.connect()
	connecting("silent server after a good one")
	m.Stop()
	for name, c := range map[string]chan string{"web": web, "DNS": dns} {
		if out := <-c; out != "true 0" {
			t.Errorf("%s: enough packets sent, answers from home: %s", name, out)
		}
	}
	if out := <-other; !strings.HasPrefix(out, "true ") || out == "true 0" {
		t.Errorf("an app without the VPN gets no answer either: %s", out)
	}
}
