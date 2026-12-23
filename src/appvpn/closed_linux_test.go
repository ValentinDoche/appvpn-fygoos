package appvpn

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// closeConnections opens connections, waits for a line, then sends and closes
// them all at once, as an app that stops: the server still sends, and the last
// packets are still to be sent.
func closeConnections(network, addr, device string) {
	d := net.Dialer{Timeout: time.Second, Control: func(_, _ string, c syscall.RawConn) (err error) {
		c.Control(func(fd uintptr) {
			if err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TOS, appTag); err == nil && network[3] == '6' {
				err = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_TCLASS, appTag)
			}
			if err == nil && device != "" {
				err = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
			}
		})
		return err
	}}
	var conns []net.Conn
	for range 20 {
		conn, err := d.Dial(network, addr)
		if err != nil {
			panic(err)
		}
		go io.Copy(io.Discard, conn) // closed with something unread, it would only be reset
		conns = append(conns, conn)
	}
	fmt.Println("ready")
	os.Stdin.Read(make([]byte, 1))
	for _, conn := range conns {
		conn.Write([]byte("last words"))
		conn.Close()
	}
	fmt.Println(`{}`)
	time.Sleep(3 * time.Second)
}

// closing starts closeConnections as the app; the function returned closes them.
func (l lab) closing(network, addr, device string) func() {
	l.t.Helper()
	cmd := helper("close", nil, appUID, network, addr, device)
	r := l.reporter(cmd)
	l.t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return func() { r.read() }
}

// The two tests below fail: they show the known limits that the other network
// tests leave out (kernelAnswer and expectTail in leak_linux_test.go). Once
// fixed, remove these exceptions.

func TestNetnsWhatTheKernelAnswersForAClosedSocketStaysInTheTunnel(t *testing.T) {
	l := newLab(t)
	l.apply(true, "10.2.0.1", appUID)
	if err := tunnelUp(l.wireGuardAtHome(51820)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(routeTunnel(), allowLoopbackDNS()); err != nil {
		t.Fatal(err)
	}
	// The traffic closes connections all the time while the server still sends.
	w := l.watchLeaks()
	k := w.during(func() { time.Sleep(2 * time.Second) })
	t.Logf("%s", k)
	if k.of("app ") > 0 {
		t.Errorf("LEAK of %d packets: %s", k.of("app "), k)
	}
}

func TestNetnsAConnectionOpenBeforeTheProtectionSendsNothingMoreOnceClosed(t *testing.T) {
	for _, c := range []struct{ name, network, ip, device string }{
		{"IPv4", "tcp4", "1.1.1.1", ""},
		{"IPv4, bound to the home interface", "tcp4", "1.1.1.1", "home0"},
		{"IPv6", "tcp6", "[" + webIP6 + "]", ""},
		{"IPv6, bound to the home interface", "tcp6", "[" + webIP6 + "]", "home0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLab(t)
			end := l.closing(c.network, c.ip+":"+streaming, c.device)
			l.apply(true, "", appUID)
			w := l.watchLeaks()
			k := w.during(func() { end(); time.Sleep(2 * time.Second) })
			t.Logf("%s", k)
			if k.of("app ") > 0 {
				t.Errorf("LEAK of %d packets: %s", k.of("app "), k)
			}
		})
	}
}
