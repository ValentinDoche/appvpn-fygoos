package appvpn

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// The leak counter. The selected app and another one send the same traffic;
// each marks its packets (DSCP, which survives the DNS rewrite and is on a SYN
// too), and a packet socket in the home namespace counts all that arrives
// there, answered or not.
const (
	appTag   = 0x20
	otherTag = 0x40
	boundTag = 0x80 // added by a socket bound to the home interface
	lanTag   = 0x04 // added for the resolvers of the home router

	webIP6    = "2001:db8:ffff::1" // on the internet, behind the home router
	router6   = "2001:db8:1::1"
	vpnServer = "203.0.113.9" // reached by the home connection
	tunnelIP4 = "10.5.0.2"
	streaming = "8000" // TCP port that sends and reads until the client leaves
	settle    = 700 * time.Millisecond
	maxTail   = 50 // packets
	tailTime  = 3 * time.Second
)

// kinds are the sorts of packets that the traffic has.
var kinds = []string{"udp4", "tcp4", "udp4 dns", "tcp4 dns", "udp6", "tcp6", "udp6 dns", "tcp6 dns"}

// kernelAnswer is a reset or an ICMP error that the kernel sends from the
// tunnel's address for a socket the app has closed: no user sends it.
const kernelAnswer = "app closed"

// report is what the helpers answer to each line on their input.
type report struct {
	Counts  map[string]int    // "app udp4 dns", or "udp4 dns" from sendTraffic
	Samples map[string]string // the first packet of each
	Drops   int               // packets that the counter could not read
	Address int               // packets from the tunnel's address, whoever sent them
	LastApp time.Time         // when the last packet of the app arrived
}

// answerReports prints the report of get for each line read, until the end of
// the input.
func answerReports(get func() report) {
	fmt.Println("ready")
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		data, _ := json.Marshal(get())
		fmt.Println(string(data))
	}
}

// countPackets counts what arrives by peer0, in the home namespace.
func countPackets() {
	const all = 0x0300 // ETH_P_ALL, in network order
	link, err := net.InterfaceByName("peer0")
	if err != nil {
		panic(err)
	}
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, all)
	if err == nil {
		err = errors.Join(syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUFFORCE, 64<<20),
			syscall.Bind(fd, &syscall.SockaddrLinklayer{Protocol: all, Ifindex: link.Index}))
	}
	if err != nil {
		panic(err)
	}
	var mu sync.Mutex
	r := report{Counts: map[string]int{}, Samples: map[string]string{}}
	go func() {
		for buf := make([]byte, 128); ; {
			n, from, err := syscall.Recvfrom(fd, buf, 0)
			if err != nil {
				continue
			}
			if ll, ok := from.(*syscall.SockaddrLinklayer); !ok || ll.Pkttype == 4 { // PACKET_OUTGOING
				continue
			}
			who, kind, what := classify(buf[:n])
			if who == "" {
				continue
			}
			mu.Lock()
			if strings.HasPrefix(what, tunnelIP4+" ") {
				r.Address++
			}
			if r.Counts[who+" "+kind]++; r.Samples[who+" "+kind] == "" {
				r.Samples[who+" "+kind] = what
			}
			if strings.HasPrefix(who, "app") {
				r.LastApp = time.Now()
			}
			mu.Unlock()
		}
	}()
	answerReports(func() report {
		time.Sleep(50 * time.Millisecond) // what is on its way
		var stats struct{ packets, drops uint32 }
		size := uint32(unsafe.Sizeof(stats))
		const packetStatistics = 6
		if _, _, errno := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(fd), syscall.SOL_PACKET, packetStatistics,
			uintptr(unsafe.Pointer(&stats)), uintptr(unsafe.Pointer(&size)), 0); errno != 0 {
			panic(errno)
		}
		mu.Lock()
		defer mu.Unlock()
		last := r
		last.Drops = int(stats.drops)
		r = report{Counts: map[string]int{}, Samples: map[string]string{}}
		return last
	})
}

// classify tells who sent an IP packet: "app" (and "app bound", "app lan",
// "app address" and kernelAnswer, see below), "other", "vpn" (encrypted), or
// "nas" for the rest, such as App VPN's own questions and neighbour discovery.
// who is empty when it is not IP.
func classify(b []byte) (who, kind, what string) {
	var tos, proto byte
	var src, dst netip.Addr
	var payload []byte
	family := "4"
	switch {
	case len(b) >= 20 && b[0]>>4 == 4:
		tos, proto = b[1], b[9]
		src, _ = netip.AddrFromSlice(b[12:16])
		dst, _ = netip.AddrFromSlice(b[16:20])
		payload = b[min(len(b), int(b[0]&15)*4):]
	case len(b) >= 40 && b[0]>>4 == 6:
		family, tos, proto = "6", b[0]<<4|b[1]>>4, b[6]
		src, _ = netip.AddrFromSlice(b[8:24])
		dst, _ = netip.AddrFromSlice(b[24:40])
		payload = b[40:]
	default:
		return "", "", ""
	}
	port := 0
	switch {
	case proto == syscall.IPPROTO_UDP:
		kind = "udp" + family
	case proto == syscall.IPPROTO_TCP:
		kind = "tcp" + family
	default:
		kind = fmt.Sprintf("ip%s proto %d", family, proto)
	}
	if len(payload) >= 4 && (proto == syscall.IPPROTO_UDP || proto == syscall.IPPROTO_TCP) {
		port = int(payload[2])<<8 | int(payload[3])
		if port == 53 {
			kind += " dns"
		}
	}
	if proto == syscall.IPPROTO_ICMP || proto == syscall.IPPROTO_ICMPV6 {
		tos = 0 // the kernel's errors have a mark of their own, 0xc0
	}
	switch tos & 0xfc {
	case appTag:
		who = "app"
	case appTag | boundTag:
		who = "app bound"
	case appTag | lanTag:
		who = "app lan"
	case otherTag, otherTag | boundTag, otherTag | lanTag:
		who = "other"
	}
	switch {
	case who != "":
	case src.String() == tunnelIP4:
		who = "app address"
		if proto == syscall.IPPROTO_ICMP || proto == syscall.IPPROTO_TCP && len(payload) > 13 && payload[13]&4 != 0 {
			who = kernelAnswer
		}
	case dst.String() == vpnServer && proto == syscall.IPPROTO_UDP:
		who = "vpn"
	default:
		who = "nas"
	}
	return who, kind, fmt.Sprintf("%s > %s port %d, %s, % x", src, dst, port, kind, payload[:min(len(payload), 24)])
}

// sendTraffic sends every kind of packet without a pause, marked with tag,
// until its input ends. Nothing it sends may reach the home network when it is
// the selected app: no address of the local network but its resolver.
func sendTraffic(tag int) {
	var mu sync.Mutex
	r := report{Counts: map[string]int{}}
	sent := func(network, addr string) {
		kind := network
		if strings.HasSuffix(addr, ":53") {
			kind += " dns"
		}
		mu.Lock()
		r.Counts[kind]++
		mu.Unlock()
	}
	control := func(addr, device string) func(string, string, syscall.RawConn) error {
		tag := tag
		if device != "" {
			tag |= boundTag
		} else if strings.Contains(addr, router6) || addr == "192.168.1.1:853" {
			tag |= lanTag
		}
		return func(network, _ string, c syscall.RawConn) (err error) {
			c.Control(func(fd uintptr) {
				if strings.HasSuffix(network, "6") {
					err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_TCLASS, tag)
				} else {
					err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, tag)
				}
				if device != "" {
					err = errors.Join(err, syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device))
				}
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, "traffic:", err)
			}
			return err
		}
	}
	// One socket for all: each packet is routed on its own.
	udp := func(network, addr, device string) {
		lc := net.ListenConfig{Control: control(addr, device)}
		conn, err := lc.ListenPacket(context.Background(), network, ":0")
		if err != nil {
			panic(err)
		}
		dst, _ := net.ResolveUDPAddr(network, addr)
		for ; ; time.Sleep(time.Millisecond) {
			conn.WriteTo([]byte("x"), dst)
			sent(network, addr)
		}
	}
	// Connections, kept for the given time: the kernel caches their route.
	dial := func(network, addr, device string, keep time.Duration) {
		d := net.Dialer{Timeout: 300 * time.Millisecond, Control: control(addr, device)}
		for ; ; time.Sleep(2 * time.Millisecond) {
			sent(network, addr)
			conn, err := d.Dial(network, addr)
			if err != nil {
				continue
			}
			if network[:3] == "tcp" {
				go io.Copy(io.Discard, conn)
			}
			for end := time.Now().Add(keep); time.Now().Before(end); time.Sleep(time.Millisecond) {
				conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
				// A UDP socket goes on after an error, as a torrent app does.
				if _, err := conn.Write([]byte("x")); err != nil && network[:3] == "tcp" {
					break
				}
				sent(network, addr)
			}
			conn.Close()
		}
	}
	for _, addr := range []string{"1.1.1.1:80", "1.1.1.1:53", "192.168.1.1:53", "127.0.0.53:53", "192.168.1.1:853"} {
		go udp("udp4", addr, "")
		go dial("tcp4", addr, "", 0)
	}
	for _, addr := range []string{"[" + webIP6 + "]:80", "[" + webIP6 + "]:53", "[" + router6 + "]:53", "[" + router6 + "]:853"} {
		go udp("udp6", addr, "")
		go dial("tcp6", addr, "", 0)
	}
	for _, ip := range []string{"1.1.1.1", "[" + webIP6 + "]"} {
		family := "4"
		if ip[0] == '[' {
			family = "6"
		}
		go dial("tcp"+family, ip+":"+streaming, "", 200*time.Millisecond)
		go dial("tcp"+family, ip+":"+streaming, "", time.Hour)
		go dial("udp"+family, ip+":443", "", time.Hour)
		// An app that chose the home interface in its settings.
		go udp("udp"+family, ip+":444", "home0")
		go udp("udp"+family, ip+":53", "home0")
		go dial("tcp"+family, ip+":"+streaming, "home0", 200*time.Millisecond)
	}
	answerReports(func() report {
		mu.Lock()
		defer mu.Unlock()
		last := r
		r = report{Counts: map[string]int{}}
		return last
	})
}

// serveStream sends on every connection to the streaming port, and reads,
// until the client leaves.
func serveStream() {
	l, err := net.Listen("tcp", ":"+streaming)
	if err != nil {
		panic(err)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go io.Copy(io.Discard, c)
		go func() {
			defer c.Close()
			for {
				c.SetWriteDeadline(time.Now().Add(2 * time.Second))
				if _, err := c.Write([]byte("stream")); err != nil {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}
}

// reporter is a helper that answers a report for each line.
type reporter struct {
	t   *testing.T
	in  io.Writer
	out *bufio.Reader
}

func (l lab) reporter(cmd *exec.Cmd) reporter {
	l.t.Helper()
	in, err := cmd.StdinPipe()
	if err != nil {
		l.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		l.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		l.t.Fatal(err)
	}
	r := reporter{l.t, in, bufio.NewReader(out)}
	if line, err := r.out.ReadString('\n'); err != nil {
		l.t.Fatalf("helper: %q, %v", line, err)
	}
	return r
}

func (r reporter) read() report {
	r.t.Helper()
	var res report
	fmt.Fprintln(r.in)
	line, err := r.out.ReadString('\n')
	if err == nil {
		err = json.Unmarshal([]byte(line), &res)
	}
	if err != nil {
		r.t.Fatalf("helper: %q, %v", line, err)
	}
	return res
}

// leakWatch counts the packets of the selected app that reach the home side.
type leakWatch struct {
	lab
	home, app, other reporter
	stop             func()
}

// watchLeaks starts the traffic of both users and the counter.
func (l lab) watchLeaks() leakWatch {
	l.t.Helper()
	// A second count, at the exit and by user: it also sees the processes that
	// App VPN itself runs as the app (its leak test).
	var undo []func()
	w := leakWatch{lab: l, stop: func() {
		for _, f := range undo {
			f()
		}
		undo = nil
	}}
	l.t.Cleanup(func() { w.stop() })
	for _, cmd := range []string{"iptables", "ip6tables"} {
		rule := "POSTROUTING -o home0 -m owner --uid-owner " + strconv.Itoa(appUID) + " -m mark ! --mark " + encryptedMarkStr
		l.sh(cmd + " -w 5 -t mangle -A " + rule)
		undo = append(undo, func() { exec.Command("sh", "-c", cmd+" -w 5 -t mangle -D "+rule).Run() })
	}
	start := func(cmd *exec.Cmd) reporter {
		l.t.Helper()
		r := l.reporter(cmd)
		undo = append(undo, func() { cmd.Process.Kill(); cmd.Wait() })
		return r
	}
	w.home = start(helper("count", []string{"nsenter", "-t", strconv.Itoa(l.home), "-n"}, 0))
	w.app = start(helper("traffic", nil, appUID, strconv.Itoa(appTag)))
	w.other = start(helper("traffic", nil, otherUID, strconv.Itoa(otherTag)))
	return w
}

// leaks is what came out during a phase.
type leaks struct {
	report
	tried map[string]int // by the app
	byUID int            // packets counted at the exit
}

func (w leakWatch) byUID() int {
	w.t.Helper()
	total := 0
	for _, cmd := range []string{"iptables", "ip6tables"} {
		for _, line := range strings.Split(w.sh(cmd+" -w 5 -t mangle -nvxL POSTROUTING"), "\n") {
			if f := strings.Fields(line); len(f) > 0 && strings.Contains(line, "home0") && strings.Contains(line, "owner UID match") {
				n, _ := strconv.Atoi(f[0])
				total += n
			}
		}
	}
	return total
}

// during runs a step and counts what comes out until settle after its end.
// Both users must have sent every kind of packet, and those of the other one
// must have arrived: without them a count of zero would say nothing.
func (w leakWatch) during(step func()) leaks {
	w.t.Helper()
	w.home.read()
	w.app.read()
	before := w.byUID()
	step()
	time.Sleep(settle)
	res := leaks{report: w.home.read(), tried: w.app.read().Counts, byUID: w.byUID() - before}
	// Whatever protects the app or not: even an exposed app has another address.
	if res.Address > 0 {
		w.t.Errorf("LEAK of %d packets from the tunnel's address: %s", res.Address, res)
	}
	if res.Drops > 0 {
		w.t.Errorf("the counter lost %d packets", res.Drops)
	}
	for _, kind := range kinds {
		if res.tried[kind] == 0 || res.Counts["other "+kind] == 0 {
			w.t.Errorf("%s: the app tried %d times, %d packets of the other one arrived",
				kind, res.tried[kind], res.Counts["other "+kind])
		}
	}
	return res
}

// of adds the counts whose name starts so: "app " is all that the app sent.
func (k leaks) of(prefix string) int {
	total := 0
	for key, n := range k.Counts {
		if strings.HasPrefix(key, prefix) {
			total += n
		}
	}
	return total
}

func (k leaks) String() string {
	var keys []string
	tried, other := 0, 0
	for key, n := range k.Counts {
		if strings.HasPrefix(key, "app ") {
			keys = append(keys, fmt.Sprintf("%s: %d (%s)", key, n, k.Samples[key]))
		} else if strings.HasPrefix(key, "other ") {
			other += n
		}
	}
	for _, n := range k.tried {
		tried += n
	}
	slices.Sort(keys)
	return strings.TrimSpace(fmt.Sprintf("app: %d arrived, %d at the exit, %d tries; other: %d arrived. %s",
		k.of("app "), k.byUID, tried, other, strings.Join(keys, "; ")))
}

// expectNone wants no packet of the app, but for the kinds starting with except:
// each of these is a known limit, explained where it is used.
func (w leakWatch) expectNone(when string, k leaks, except ...string) {
	w.t.Helper()
	w.t.Logf("%s: %s", when, k)
	leaked := k.of("app ")
	for _, prefix := range except {
		leaked -= k.of(prefix)
	}
	if leaked > 0 || k.byUID > 0 && len(except) == 0 {
		w.t.Errorf("%s: LEAK of %d packets: %s", when, leaked, k)
	}
}

// expectTail is expectNone just after the app was not protected. Known limit:
// what a closed connection still had to send (its socket has no owner any more
// for iptables) when an app bound it to the home interface (which hides the
// IPv6 "unreachable" route). Both at once: a few packets of a connection that
// was open before App VPN protected the app.
func (w leakWatch) expectTail(when string, k leaks) {
	w.t.Helper()
	w.expectNone(when, k, "app bound tcp6")
	if n := k.of("app bound tcp6"); n > maxTail || k.byUID > 0 {
		w.t.Errorf("%s: LEAK: more than the end of the open connections: %s", when, k)
	}
}

// expectEvery wants packets of the app of every kind: nothing protects it.
func (w leakWatch) expectEvery(when string, k leaks) {
	w.t.Helper()
	w.t.Logf("%s: %s", when, k)
	for _, kind := range kinds {
		if k.Counts["app "+kind]+k.Counts["app bound "+kind]+k.Counts["app lan "+kind] == 0 {
			w.t.Errorf("%s: the counter sees no %s of the app", when, kind)
		}
	}
	if k.byUID == 0 {
		w.t.Errorf("%s: nothing counted at the exit", when)
	}
}

// wireGuardAtHome is wireGuardServer on the internet side: the encrypted
// packets, which keep the app as their owner, leave by the home connection.
func (l lab) wireGuardAtHome(port uint16) TunnelConfig {
	l.t.Helper()
	k := l.wireGuardKeys()
	out, err := helper("wgserver", []string{"nsenter", "-t", strconv.Itoa(l.home), "-n"}, 0,
		strconv.Itoa(int(port)), hex.EncodeToString(k.server), hex.EncodeToString(k.clientPub)).Output()
	if err != nil {
		l.t.Fatalf("WireGuard server: %v: %s", err, out)
	}
	return l.serveBehindWireGuard(k, fmt.Sprintf("nsenter -t %d -n", l.home), netip.AddrPortFrom(netip.MustParseAddr(vpnServer), port))
}

func TestNetnsEachLayerBlocksAloneAndTheCounterSeesALeakWithoutThem(t *testing.T) {
	l := newLab(t)
	noFirewall := func() {
		if err := removeFirewall(); err != nil {
			t.Fatal(err)
		}
	}
	noRouting := func() {
		if err := errors.Join(removeRouting(), removeRouting6()); err != nil {
			t.Fatal(err)
		}
	}
	both := func() { l.apply(true, "", appUID) }
	nothing := func() {}

	both()
	w := l.watchLeaks()
	w.expectNone("both layers", w.during(nothing))
	w.expectNone("firewall alone", w.during(noRouting))
	w.expectNone("both again", w.during(both))
	// The routing alone does not stop the encrypted DNS (853) nor the IPv6 DNS
	// asked to the home router, nor a socket bound to the home interface.
	w.expectNone("routing alone", w.during(noFirewall), "app lan", "app bound")
	w.expectEvery("neither", w.during(noRouting))
	w.during(both)
	time.Sleep(tailTime)
	w.expectNone("both, once the open connections ended", w.during(nothing))
	w.expectNone("firewall alone, again", w.during(noRouting), "app tcp", "app bound tcp")
	w.expectEvery("neither, the other way", w.during(noFirewall))
}
