package appvpn

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const testFamily = 0x1c // of WireGuard, given by the kernel at run time

// nlMessage is one netlink message of a reply. Its sequence number is the one
// of the request plus seqOff.
type nlMessage struct {
	typ, flags uint16
	seqOff     uint32
	data       []byte
}

func (m nlMessage) bytes(seq uint32) []byte {
	b := make([]byte, align4(16+len(m.data)))
	ne.PutUint32(b, uint32(16+len(m.data)))
	ne.PutUint16(b[4:], m.typ)
	ne.PutUint16(b[6:], m.flags)
	ne.PutUint32(b[8:], seq+m.seqOff)
	copy(b[16:], m.data)
	return b
}

// genl puts the generic netlink header before the attributes.
func genl(a attrs) []byte { return append(make([]byte, 4), a...) }

func errno(e syscall.Errno) []byte { return ne.AppendUint32(nil, uint32(-int32(e))) }

func ack() nlMessage { return nlMessage{typ: syscall.NLMSG_ERROR, data: errno(0)} }

func refused(e syscall.Errno) nlMessage { return nlMessage{typ: syscall.NLMSG_ERROR, data: errno(e)} }

func done() nlMessage {
	return nlMessage{typ: syscall.NLMSG_DONE, flags: syscall.NLM_F_MULTI, data: errno(0)}
}

func familyIs(id []byte) nlMessage {
	var a attrs
	a.str(ctrlAttrFamilyName, "wireguard")
	a.add(ctrlAttrFamilyID, id)
	return nlMessage{typ: genlIDCtrl, data: genl(a)}
}

func familyFound() nlMessage { return familyIs(ne.AppendUint16(nil, testFamily)) }

// answer is a reply of these messages, received at once.
func answer(messages ...nlMessage) func(seq uint32) []byte {
	return func(seq uint32) []byte {
		var b []byte
		for _, m := range messages {
			b = append(b, m.bytes(seq)...)
		}
		return b
	}
}

// fakeKernel answers each request with the next reply, and touches nothing. It
// is a TCP connection: a netlink socket only talks to the real kernel, and TCP
// ignores the netlink address given with each request.
func fakeKernel(t *testing.T, replies ...func(seq uint32) []byte) (*nlConn, func() [][]byte) {
	t.Helper()
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	c := &nlConn{fd: fd}
	t.Cleanup(c.close)
	// A reply that is not understood must fail the test, not hang it.
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 5}); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Connect(fd, &syscall.SockaddrInet4{Port: l.Addr().(*net.TCPAddr).Port, Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	kernel, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { kernel.Close() })
	requests := make(chan []byte, len(replies))
	go func() {
		defer close(requests)
		for _, reply := range replies {
			req := make([]byte, 4)
			if _, err := io.ReadFull(kernel, req); err != nil {
				return
			}
			req = append(req, make([]byte, ne.Uint32(req)-4)...)
			if _, err := io.ReadFull(kernel, req[4:]); err != nil {
				return
			}
			requests <- req
			kernel.Write(reply(ne.Uint32(req[8:])))
		}
	}()
	return c, func() [][]byte {
		var all [][]byte
		for r := range requests {
			all = append(all, r)
		}
		return all
	}
}

func fill(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func setTestDevice(c *nlConn, psk []byte) error {
	return c.setDevice("appvpn0", fill(0x11), fill(0x22), psk, netip.MustParseAddrPort("203.0.113.7:51820"), encryptedMark)
}

func TestTheDeviceIsSetWithTheExactMessageOfTheKernelInterface(t *testing.T) {
	if ne.Uint16([]byte{1, 0}) != 1 {
		t.Skip("the bytes below are little-endian")
	}
	c, requests := fakeKernel(t, answer(familyFound()), answer(ack()))
	if err := setTestDevice(c, fill(0x33)); err != nil {
		t.Fatal(err)
	}
	got := requests()
	// Written by hand from linux/netlink.h, genetlink.h and wireguard.h.
	for i, want := range []string{
		`24000000 1000 0100 01000000 00000000  03 01 0000
		 0e00 0200 776972656775617264 00 0000`,
		`e8000000 1c00 0500 02000000 00000000  01 01 0000
		 0c00 0200 61707076706e30 00
		 2400 0300 ` + strings.Repeat("11", 32) + `
		 0800 0500 01000000
		 0800 0700 c1050000
		 9400 0880
		  9000 0080
		   2400 0100 ` + strings.Repeat("22", 32) + `
		   2400 0200 ` + strings.Repeat("33", 32) + `
		   0800 0300 02000000
		   1400 0400 0200 ca6c cb007107 0000000000000000
		   0600 0500 1900 0000
		   2000 0980
		    1c00 0080
		     0600 0100 0200 0000
		     0800 0200 00000000
		     0500 0300 00 000000`,
	} {
		if want = strings.Join(strings.Fields(want), ""); hex.EncodeToString(got[i]) != want {
			t.Errorf("request %d:\n got %x\nwant %s", i+1, got[i], want)
		}
	}
}

func TestAPresharedKeyIsSentOnlyWhenThereIsOne(t *testing.T) {
	for name, psk := range map[string][]byte{"none": nil, "empty": {}, "too short": fill(1)[:31]} {
		c, requests := fakeKernel(t, answer(familyFound()), answer(ack()))
		if err := setTestDevice(c, psk); err != nil {
			t.Fatal(err)
		}
		peers := parseList(parseMap(requests()[1][20:])[wgdevicePeers])
		if len(peers) != 1 {
			t.Fatalf("%s: %d peers", name, len(peers))
		}
		if v, ok := parseMap(peers[0].data)[wgpeerPresharedKey]; ok {
			t.Errorf("%s: preshared key %x sent", name, v)
		}
	}
}

func TestARefusalOfTheKernelIsReportedWithItsReason(t *testing.T) {
	c, _ := fakeKernel(t, answer(refused(syscall.ENOENT)), answer(refused(syscall.ENOENT)))
	if err := setTestDevice(c, nil); !errors.Is(err, syscall.ENOENT) || !strings.Contains(err.Error(), "wireguard netlink family") {
		t.Errorf("set, kernel without WireGuard: err = %v", err)
	}
	if _, err := c.peers("appvpn0"); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("read, kernel without WireGuard: err = %v", err)
	}
	c, _ = fakeKernel(t, answer(familyFound()), answer(refused(syscall.EPERM)))
	if err := setTestDevice(c, nil); !errors.Is(err, syscall.EPERM) || !strings.Contains(err.Error(), "set appvpn0") {
		t.Errorf("set: err = %v", err)
	}
	c, _ = fakeKernel(t, answer(familyFound()), answer(refused(syscall.ENODEV)))
	if peers, err := c.peers("appvpn0"); !errors.Is(err, syscall.ENODEV) || peers != nil {
		t.Errorf("no interface: peers %v, err = %v", peers, err)
	}
}

func TestAFamilyReplyWithoutAnUsableIDIsAnError(t *testing.T) {
	for name, reply := range map[string]nlMessage{
		"no message":     ack(),
		"no attribute":   {typ: genlIDCtrl, data: genl(nil)},
		"no id":          {typ: genlIDCtrl, data: genl(attrs{8, 0, 9, 0, 1, 2, 3, 4})},
		"id of one byte": familyIs([]byte{0x1c}),
		"cut attribute":  {typ: genlIDCtrl, data: genl(attrs{6, 0, 1, 0, 0x1c})},
		"cut header":     {typ: genlIDCtrl, data: []byte{1, 2}},
	} {
		c, _ := fakeKernel(t, answer(reply))
		if id, err := c.wgFamily(); err == nil {
			t.Errorf("%s: family %d, no error", name, id)
		}
	}
}

func TestAReplyWithABrokenHeaderIsAnError(t *testing.T) {
	for name, length := range map[string]uint32{"shorter than a header": 4, "longer than the reply": 4096, "huge": 0xfffffff0} {
		c, _ := fakeKernel(t, func(seq uint32) []byte {
			b := ack().bytes(seq)
			ne.PutUint32(b, length)
			return b
		})
		if err := setTestDevice(c, nil); !errors.Is(err, syscall.EINVAL) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestTheRepliesToAnotherRequestAreIgnored(t *testing.T) {
	stale := refused(syscall.EIO)
	stale.seqOff = 41
	c, _ := fakeKernel(t, answer(stale, familyFound()), answer(stale, ack()))
	if err := setTestDevice(c, nil); err != nil {
		t.Errorf("err = %v", err)
	}
}

// testPeerAttrs is a peer as the kernel describes it.
func testPeerAttrs(handshake int64) attrs {
	var a attrs
	a.add(wgpeerPublicKey, fill(0x22))
	a.add(wgpeerEndpoint, sockaddr4(netip.MustParseAddrPort("203.0.113.7:51820")))
	a.add(wgpeerHandshake, ne.AppendUint64(ne.AppendUint64(nil, uint64(handshake)), 500))
	a.add(wgpeerRx, ne.AppendUint64(nil, 1<<40))
	a.add(wgpeerTx, ne.AppendUint64(nil, 7))
	return a
}

// device is one message of a dump, with these peers.
func device(peers ...attrs) nlMessage {
	var list, d attrs
	for _, p := range peers {
		list.nested(0, p)
	}
	d.str(wgdeviceIfname, "appvpn0")
	d.nested(wgdevicePeers, list)
	return nlMessage{typ: testFamily, flags: syscall.NLM_F_MULTI, data: genl(d)}
}

func readPeers(t *testing.T, dump ...nlMessage) ([]peerStatus, error) {
	t.Helper()
	c, _ := fakeKernel(t, answer(familyFound()), answer(dump...))
	return c.peers("appvpn0")
}

func TestThePeersOfEveryMessageOfADumpAreRead(t *testing.T) {
	c, requests := fakeKernel(t, answer(familyFound()),
		answer(device(testPeerAttrs(1700000000)), device(testPeerAttrs(0)), done()))
	got, err := c.peers("appvpn0")
	if err != nil {
		t.Fatal(err)
	}
	want := []peerStatus{
		{endpoint: "203.0.113.7:51820", handshake: time.Unix(1700000000, 500), rx: 1 << 40, tx: 7},
		{endpoint: "203.0.113.7:51820", rx: 1 << 40, tx: 7}, // never answered
	}
	if !slices.Equal(got, want) {
		t.Errorf("peers:\n got %+v\nwant %+v", got, want)
	}
	req := requests()[1]
	if flags := ne.Uint16(req[6:]); flags != syscall.NLM_F_REQUEST|syscall.NLM_F_DUMP || req[16] != wgCmdGetDevice {
		t.Errorf("flags %#x, command %d", flags, req[16])
	}
	if name := parseMap(req[20:])[wgdeviceIfname]; string(name) != "appvpn0\x00" {
		t.Errorf("interface %q", name)
	}
}

func TestADeviceWithoutPeerHasNoStatus(t *testing.T) {
	for name, dump := range map[string][]nlMessage{
		"no message": {done()}, "no peer": {device(), done()},
		"no attribute": {{typ: testFamily, flags: syscall.NLM_F_MULTI, data: genl(nil)}, done()},
	} {
		if peers, err := readPeers(t, dump...); err != nil || len(peers) != 0 {
			t.Errorf("%s: peers %+v, err %v", name, peers, err)
		}
	}
}

func TestAttributesOfAPeerThatAreTooShortAreLeftOut(t *testing.T) {
	var p attrs
	p.add(wgpeerEndpoint, []byte{2, 0, 1, 2, 3, 4, 5})
	p.add(wgpeerHandshake, fill(1)[:15])
	p.add(wgpeerRx, fill(1)[:7])
	p.add(wgpeerTx, nil)
	peers, err := readPeers(t, device(p), done())
	if err != nil || !slices.Equal(peers, []peerStatus{{}}) {
		t.Errorf("peers %+v, err %v", peers, err)
	}
}

func TestAnEndpointInIPv6IsNotReadAsIPv4(t *testing.T) {
	ep := append(ne.AppendUint16(nil, syscall.AF_INET6), fill(9)[:26]...)
	var p attrs
	p.add(wgpeerEndpoint, ep)
	if peers, err := readPeers(t, device(p), done()); err != nil || len(peers) != 1 || peers[0].endpoint != "" {
		t.Errorf("peers %+v, err %v", peers, err)
	}
}

func TestAHandshakeBeforeTheEpochIsNoHandshake(t *testing.T) {
	if peers, err := readPeers(t, device(testPeerAttrs(-1)), done()); err != nil || len(peers) != 1 || !peers[0].handshake.IsZero() {
		t.Errorf("peers %+v, err %v", peers, err)
	}
}

func TestAttributesArePaddedButKeepTheirRealLength(t *testing.T) {
	for n := range 6 {
		var a attrs
		a.add(5, fill(0xff)[:n])
		a.add(6, []byte{1})
		if len(a) != align4(4+n)+8 || int(ne.Uint16(a)) != 4+n {
			t.Errorf("%d bytes: % x", n, []byte(a))
		}
		list := parseList(a)
		if len(list) != 2 || len(list[0].data) != n || list[0].typ != 5 || list[1].typ != 6 {
			t.Errorf("%d bytes: read %+v", n, list)
		}
	}
}

func TestAListOfAttributesStopsAtTheFirstBrokenOne(t *testing.T) {
	var good attrs
	good.u32(1, 42)
	for name, broken := range map[string][]byte{
		"length zero": {0, 0, 2, 0, 1, 1, 1, 1}, "length below the header": {3, 0, 2, 0}, "longer than the list": {9, 0, 2, 0, 1, 1, 1, 1},
		"longest": {0xff, 0xff, 2, 0}, "cut header": {8, 0, 2}, "nothing": {},
	} {
		if list := parseList(append(slices.Clone(good), broken...)); len(list) != 1 || ne.Uint32(list[0].data) != 42 {
			t.Errorf("%s: %+v", name, list)
		}
	}
	// The padding of the last attribute may be missing.
	if list := parseList([]byte{5, 0, 1, 0, 7}); len(list) != 1 || !bytes.Equal(list[0].data, []byte{7}) {
		t.Errorf("without padding: %+v", list)
	}
}

func TestTheFlagsOfAnAttributeAreNotPartOfItsType(t *testing.T) {
	var inner, a attrs
	inner.u16(3, 9)
	a.nested(8, inner)
	a.add(0x4000|9, []byte{1}) // NLA_F_NET_BYTEORDER
	m := parseMap(a)
	if !bytes.Equal(m[8], inner) || !bytes.Equal(m[9], []byte{1}) {
		t.Errorf("read %v", m)
	}
}

func TestAServerAddressIsInNetworkOrder(t *testing.T) {
	want := []byte{0, 0, 0x01, 0xbb, 1, 2, 3, 4, 0, 0, 0, 0, 0, 0, 0, 0}
	ne.PutUint16(want, syscall.AF_INET)
	for _, addr := range []string{"1.2.3.4:443", "[::ffff:1.2.3.4]:443"} {
		if got := sockaddr4(netip.MustParseAddrPort(addr)); !bytes.Equal(got, want) {
			t.Errorf("%s: % x", addr, got)
		}
	}
	if binary.BigEndian.Uint16(want[2:]) != 443 {
		t.Error("the expected bytes are wrong")
	}
}

// Only reads: any user may ask the kernel for its own control family.
func TestTheRealKernelAnswersARequest(t *testing.T) {
	c, err := dialGenl()
	if err != nil {
		t.Skipf("no generic netlink here: %v", err)
	}
	defer c.close()
	for name, want := range map[string]error{"nlctrl": nil, "appvpn-none": syscall.ENOENT} {
		var p attrs
		p.str(ctrlAttrFamilyName, name)
		msgs, err := c.request(genlIDCtrl, 0, ctrlCmdGetFamily, p)
		if !errors.Is(err, want) {
			t.Fatalf("%s: err = %v, want %v", name, err, want)
		}
		if want == nil && (len(msgs) != 1 || ne.Uint16(parseMap(msgs[0])[ctrlAttrFamilyID]) != genlIDCtrl) {
			t.Errorf("%s: %x", name, msgs)
		}
	}
}

func TestAKernelThatDoesNotAnswerIsAnErrorAfterAWhile(t *testing.T) {
	t.Parallel() // waits for the real time limit
	c, err := dialGenl()
	if err != nil {
		t.Skipf("no generic netlink here: %v", err)
	}
	answer := make(chan error, 1)
	start := time.Now()
	go func() {
		// The kernel ignores a message of this type, and sends nothing back.
		_, err := c.request(syscall.NLMSG_NOOP, 0, 0, nil)
		answer <- err
	}()
	select {
	case err := <-answer:
		c.close()
		if took := time.Since(start); !errors.Is(err, syscall.EAGAIN) || took < netlinkWait/2 {
			t.Errorf("err = %v after %s", err, took)
		}
	case <-time.After(3 * netlinkWait):
		t.Fatal("still waiting for the kernel")
	}
}

func TestASignalDoesNotEndTheWaitForTheKernel(t *testing.T) {
	c, _ := fakeKernel(t, func(seq uint32) []byte {
		time.Sleep(300 * time.Millisecond)
		return answer(ack())(seq)
	})
	thread, done := make(chan int, 1), make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		thread <- syscall.Gettid()
		_, err := c.request(testFamily, syscall.NLM_F_ACK, wgCmdSetDevice, nil)
		done <- err
	}()
	id := <-thread
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("err = %v", err)
			}
			return
		case <-time.After(20 * time.Millisecond):
			// The signal of the Go runtime, which ignores one more.
			if err := syscall.Tgkill(syscall.Getpid(), id, syscall.SIGURG); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestATruncatedErrorIsNotASuccess(t *testing.T) {
	for n := range 4 {
		c, _ := fakeKernel(t, answer(familyFound()), answer(nlMessage{typ: syscall.NLMSG_ERROR, data: make([]byte, n)}))
		if err := setTestDevice(c, nil); err == nil {
			t.Errorf("%d bytes: the device is said to be set", n)
		}
	}
}

func TestADumpThatFailsHalfwayIsAnError(t *testing.T) {
	failed := done()
	failed.data = errno(syscall.EMSGSIZE)
	if peers, err := readPeers(t, device(testPeerAttrs(1)), failed); !errors.Is(err, syscall.EMSGSIZE) {
		t.Errorf("peers %+v, err %v", peers, err)
	}
	failed.data = nil
	if peers, err := readPeers(t, device(testPeerAttrs(1)), failed); err == nil {
		t.Errorf("without its code: peers %+v", peers)
	}
}

// FuzzParseList: attributes never overlap nor leave the message they come from.
func FuzzParseList(f *testing.F) {
	for _, seed := range [][]byte{nil, {0, 0, 0, 0}, {5, 0, 1, 0, 7}, {0xff, 0xff, 1, 0}, testPeerAttrs(1), device(testPeerAttrs(1)).data[4:]} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		size := 0
		for _, a := range parseList(b) {
			size += 4 + len(a.data)
			if a.typ > nlaTypeMsk {
				t.Errorf("type %#x keeps its flags", a.typ)
			}
			parseMap(a.data)
		}
		if size > len(b) {
			t.Errorf("%d bytes read from %d", size, len(b))
		}
	})
}
