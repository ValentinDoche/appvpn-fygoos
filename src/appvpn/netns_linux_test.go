package appvpn

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests load the real rules in an empty network namespace, as root:
//
//	GOOS=linux go test -c -o appvpn.test ./appvpn
//	GOOS=linux go build -o appvpn .
//	tests/network.sh <folder of both>
//
// which runs them with APPVPN_NETNS=1 in their own network and process namespaces,
// and refuses a skipped test. Two more namespaces play the home network and the
// VPN provider. appvpn0 is a veth here, unless there is a WireGuard server.
const (
	appUID   = 21001
	otherUID = 21002
)

func TestMain(m *testing.M) {
	switch os.Getenv("APPVPN_HELPER") {
	case "serve":
		serveName(os.Args[1])
	case "ask":
		fmt.Print(ask(os.Args[1], os.Args[2], ""))
	case "askfrom":
		fmt.Print(ask(os.Args[1], os.Args[2], os.Args[3]))
	case "forge":
		if err := forge(os.Args[1], os.Args[2]); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	case "listen":
		listenOn(os.Args[1], os.Args[2:])
	case "qbittorrent":
		l, err := net.Listen("tcp4", os.Args[1])
		if err != nil {
			panic(err)
		}
		fmt.Println("ready")
		http.Serve(l, &fakeQBittorrent{port: 6881, upnp: true, Server: &httptest.Server{Listener: l}})
	case "ack":
		sendACK(os.Args[1], os.Args[2])
	case "relay":
		relay(os.Args[1], os.Args[2])
	case "count":
		countPackets()
	case "traffic":
		tag, _ := strconv.Atoi(os.Args[1])
		sendTraffic(tag)
	case "close":
		closeConnections(os.Args[1], os.Args[2], os.Args[3])
	case "wgserver":
		port, _ := strconv.ParseUint(os.Args[1], 10, 16)
		private, _ := hex.DecodeString(os.Args[2])
		client, _ := hex.DecodeString(os.Args[3])
		if err := wireGuardDevice(uint16(port), private, client); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	case "openvpn":
		playOpenVPN()
	case "wait":
		time.Sleep(time.Hour)
	default:
		os.Exit(m.Run())
	}
}

// serveName answers its name on UDP and TCP, ports 53, 80 and 853, of every
// address of the namespace. One socket per address: a UDP answer must come
// from the address asked.
func serveName(name string) {
	go serveStream()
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

// ask returns the name of the server reached, or "blocked". from: the address
// of the socket, empty to let the kernel choose.
func ask(network, addr, from string) string {
	d := net.Dialer{Timeout: 700 * time.Millisecond}
	if from != "" { // an address, or an address and a port
		source, err := netip.ParseAddrPort(from)
		if err != nil {
			source = netip.AddrPortFrom(netip.MustParseAddr(from), 0)
		}
		if d.LocalAddr = net.TCPAddrFromAddrPort(source); strings.HasPrefix(network, "udp") {
			d.LocalAddr = net.UDPAddrFromAddrPort(source)
		}
	}
	conn, err := d.Dial(network, addr)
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

// forge sends a UDP packet from an address that this namespace has, whatever
// listens on the port.
func forge(from, to string) error {
	src, err := netip.ParseAddrPort(from)
	if err != nil {
		return err
	}
	dst, err := netip.ParseAddrPort(to)
	if err != nil {
		return err
	}
	const text = "forged"
	packet := binary.BigEndian.AppendUint16(nil, src.Port())
	packet = binary.BigEndian.AppendUint16(packet, dst.Port())
	packet = binary.BigEndian.AppendUint16(packet, uint16(8+len(text)))
	packet = append(append(packet, 0, 0), text...) // the length is even
	sum := uint32(syscall.IPPROTO_UDP + len(packet))
	for covered := slices.Concat(src.Addr().AsSlice(), dst.Addr().AsSlice(), packet); len(covered) > 0; covered = covered[2:] {
		sum += uint32(binary.BigEndian.Uint16(covered))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(packet[6:], ^uint16(sum))
	conn, err := net.DialIP("ip:udp", &net.IPAddr{IP: src.Addr().AsSlice()}, &net.IPAddr{IP: dst.Addr().AsSlice()})
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.Write(packet)
	return err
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
	// No death signal, here nor for the other programs of these tests: it follows the
	// thread, and the one that started an OpenVPN client ends with it. The process
	// namespace of tests/network.sh ends them all.
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid)}}
	return cmd
}

type lab struct {
	t        *testing.T
	home     int // pid in the home network's namespace
	provider int // pid in the provider's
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

// route6 checks whether the routing alone lets uid reach an IPv6 address, which
// may be followed by other options of "ip route get".
func (l lab) route6(when string, uid int, addr string, want bool) {
	l.t.Helper()
	out, err := exec.Command("ip", append(strings.Fields("-6 route get "+addr), "uid", strconv.Itoa(uid))...).CombinedOutput()
	if (err == nil) != want {
		l.t.Errorf("%s: uid %d, route to %s: %v, %s", when, uid, addr, err, out)
	}
}

// needNamespace stops a test that would change the network of the machine.
func needNamespace(t *testing.T) {
	t.Helper()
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
}

func newLab(t *testing.T) lab {
	t.Helper()
	needNamespace(t)
	l := lab{t: t}
	// The kernel must not give the traffic, which takes a new port for each
	// connection, one that a test uses here later. Of this namespace only.
	l.sh("echo 40404,40406,47047,47048,51994-51999 > /proc/sys/net/ipv4/ip_local_reserved_ports")
	// IPv6 addresses are ready at once: one that comes later is not a change
	// made by App VPN.
	l.sh("echo 0 > /proc/sys/net/ipv6/conf/default/accept_dad; ip link set lo up")
	l.home = l.namespace("home", "home0")
	l.sh("ip addr add 192.168.1.2/24 dev home0")
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'ip addr add 192.168.1.1/24 dev peer0; ip addr add 1.1.1.1/32 dev lo; ip addr add 10.2.0.1/32 dev lo; ip addr add 103.86.96.100/32 dev lo; ip addr add %s/32 dev lo; "+
		"ip -6 addr add %s/64 dev peer0 nodad; ip -6 addr add %s/128 dev lo nodad'", l.home, vpnServer, router6, webIP6))
	// As a real router, which does not answer for the addresses of the internet.
	l.sh(fmt.Sprintf("nsenter -t %d -n sh -ec 'echo 1 > /proc/sys/net/ipv4/conf/all/arp_ignore'", l.home))
	l.sh("ip route add default via 192.168.1.1")
	l.sh("ip -6 addr add 2001:db8:1::2/64 dev home0 nodad; ip -6 route add default via 2001:db8:1::1")
	l.provider = l.namespace("tunnel", "setup0")
	l.sh("ip link del setup0")
	t.Cleanup(func() { Cleanup(""); l.sh("ip link del home0"); l.endClosedConnections() })
	return l
}

// endClosedConnections waits until the kernel gives up the connections that
// their process has closed. Without the network they would last minutes, and
// send their last packets during the next test.
func (l lab) endClosedConnections() {
	l.t.Helper()
	const retries = "/proc/sys/net/ipv4/tcp_orphan_retries"
	l.sh("echo 1 > " + retries)
	defer l.sh("echo 0 > " + retries) // the kernel's default
	left := 0
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		left = 0
		for _, file := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
			data, _ := os.ReadFile(file)
			for line := range strings.SplitSeq(string(data), "\n") {
				// The state (FIN_WAIT1, LAST_ACK or CLOSING), and no inode.
				if f := strings.Fields(line); len(f) > 9 && f[9] == "0" && (f[3] == "04" || f[3] == "09" || f[3] == "0B") {
					left++
				}
			}
		}
		if left == 0 {
			return
		}
	}
	l.t.Errorf("%d closed connections are still there", left)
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
		"ip route show table 5180; ip route show table 5181"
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
	// routing part is removed to test the firewall alone.
	if err := errors.Join(removeRouting(), removeRouting6()); err != nil {
		t.Fatal(err)
	}
	w, applied := l.watchLeaks(), 0
	w.expectNone("rules replaced under load", w.during(func() {
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); applied++ {
			fr := firewallRules{uids: []int{appUID}, killSwitch: true, blockIPv6: true}
			if err := applyFirewall(fr); err != nil {
				t.Fatal(err)
			}
		}
	}))
	w.stop()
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

	if err := Cleanup(""); err != nil {
		t.Error(err)
	}
	if left := stripCounters(l.sh("iptables-save; ip6tables-save; ip rule; ip -6 rule; ip route show table all; ip -6 route show table all")); strings.Contains(left, "APPVPN") || strings.Contains(left, "518") {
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

// wireGuardKeys are those of a server and its client.
type wireGuardKeys struct{ server, serverPub, client, clientPub []byte }

func (l lab) wireGuardKeys() wireGuardKeys {
	l.t.Helper()
	pair := func() (private, public []byte) {
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			l.t.Fatal(err)
		}
		return k.Bytes(), k.PublicKey().Bytes()
	}
	var k wireGuardKeys
	k.server, k.serverPub = pair()
	k.client, k.clientPub = pair()
	return k
}

const wgServerIf = "wgserver"

// wireGuardServer starts a server on 127.0.0.1:port whose clients come out in
// the provider's namespace, and returns the client's settings. A kernel without
// WireGuard is a failure: the most important tests would not run.
func (l lab) wireGuardServer(port uint16) TunnelConfig {
	l.t.Helper()
	k := l.wireGuardKeys()
	if err := wireGuardDevice(port, k.server, k.clientPub); err != nil {
		l.t.Fatal(err)
	}
	return l.serveBehindWireGuard(k, "", netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port))
}

// wireGuardDevice creates the server's interface in the current namespace.
func wireGuardDevice(port uint16, private, client []byte) error {
	if out, err := exec.Command("ip", "link", "add", wgServerIf, "type", "wireguard").CombinedOutput(); err != nil {
		return fmt.Errorf("no WireGuard in this kernel (modprobe wireguard): %s", out)
	}
	c, err := dialGenl()
	if err != nil {
		return err
	}
	defer c.close()
	family, err := c.wgFamily()
	if err != nil {
		return err
	}
	var ip, ip6, allowed, peer, peers, d attrs
	ip.u16(wgallowedFamily, syscall.AF_INET)
	ip.add(wgallowedAddr, []byte{0, 0, 0, 0})
	ip.add(wgallowedCidr, []byte{0})
	allowed.nested(0, ip)
	// Its client refuses IPv6 by itself.
	ip6.u16(wgallowedFamily, syscall.AF_INET6)
	ip6.add(wgallowedAddr, make([]byte, 16))
	ip6.add(wgallowedCidr, []byte{0})
	allowed.nested(0, ip6)
	peer.add(wgpeerPublicKey, client)
	peer.nested(wgpeerAllowedIPs, allowed)
	peers.nested(0, peer)
	d.str(wgdeviceIfname, wgServerIf)
	d.add(wgdevicePrivateKey, private)
	d.u16(6, port) // WGDEVICE_A_LISTEN_PORT
	d.nested(wgdevicePeers, peers)
	_, err = c.request(family, syscall.NLM_F_ACK, wgCmdSetDevice, d)
	return err
}

// serveBehindWireGuard moves the server's interface to the provider's
// namespace; its UDP socket stays in the one where it was created, which "in"
// enters (empty: ours).
func (l lab) serveBehindWireGuard(k wireGuardKeys, in string, endpoint netip.AddrPort) TunnelConfig {
	l.t.Helper()
	l.sh(fmt.Sprintf("%s ip link set %s netns %d", in, wgServerIf, l.provider))
	l.sh(fmt.Sprintf("nsenter -t %[1]d -n sh -ec 'ip link set lo up; ip link set %[2]s up; ip addr add 10.2.0.1/32 dev %[2]s; ip addr add 1.1.1.1/32 dev %[2]s; ip route add 10.5.0.2 dev %[2]s'",
		l.provider, wgServerIf))
	return TunnelConfig{PrivateKey: k.client, PeerKey: k.serverPub, Server: "test", Endpoint: endpoint,
		Address: netip.MustParsePrefix(tunnelIP4 + "/32"), DNS: netip.MustParseAddr("10.2.0.1")}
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
	m.net = newKernel()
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
	m.net = newKernel()
	net.servers = []TunnelConfig{tc}
	m.connect()
	m.wg.Wait()
	expectState(t, "connect", m, StateConnected)
	release := make(chan struct{})
	locked(m, func() { m.providers[ProviderNordVPN] = slowProvider{fakeProvider{net}, release} })
	network := func() string {
		return stripCounters(l.sh("ip -4 rule; ip -6 rule; ip -4 route show table all; ip -6 route show table all; ip -o link; iptables-save | grep -v '^#'; ip6tables-save | grep -v '^#'"))
	}
	answer := make(chan error, 1)
	go func() { answer <- m.Reconnect(context.Background()) }()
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
	m.net = newKernel()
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
	w := l.watchLeaks()
	step := func(when string, do func()) { t.Helper(); w.expectNone(when, w.during(do)) }
	step("silent server", func() {
		m.connect()
		connecting("silent server")
	})
	step("interface down and up during the wait", func() {
		l.sh("ip link set appvpn0 down; ip link set appvpn0 up")
		connecting("interface down and up during the wait")
	})
	step("reconnection during the wait", func() {
		m.Reconnect(context.Background())
		connecting("reconnection during the wait")
	})
	step("good server", func() {
		answer(good)
		if err := m.SetLocation(context.Background(), Location{Country: "CH"}); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		expectState(t, "good server", m, StateConnected)
		l.expect("good server", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	})
	step("interface down, then repaired", func() {
		l.sh("ip link set appvpn0 down")
		m.tick(time.Now(), true) // repaired
		time.Sleep(200 * time.Millisecond)
		m.tick(time.Now(), true)
		expectState(t, "repaired", m, StateConnected)
	})
	step("interface lost", func() {
		l.sh("ip link del appvpn0")
		if !m.tick(time.Now().Add(stableAfter), false) {
			t.Error("the lost interface is not replaced")
		}
	})
	step("silent server after a good one", func() {
		answer(silent)
		m.connect()
		connecting("silent server after a good one")
	})
	step("stopped", m.Stop)
}
