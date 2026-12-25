//go:build linux

// WireGuard configuration over generic netlink, standard library only (no wg
// tool on FygoOS).
package appvpn

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"syscall"
	"time"
)

const (
	genlIDCtrl         = 0x10
	ctrlCmdGetFamily   = 3
	ctrlAttrFamilyID   = 1
	ctrlAttrFamilyName = 2

	wgCmdGetDevice = 0
	wgCmdSetDevice = 1

	wgdeviceIfname     = 2
	wgdevicePrivateKey = 3
	wgdeviceFlags      = 5
	wgdeviceFwmark     = 7
	wgdevicePeers      = 8
	wgdeviceFReplace   = 1

	wgpeerPublicKey    = 1
	wgpeerPresharedKey = 2
	wgpeerFlags        = 3
	wgpeerEndpoint     = 4
	wgpeerKeepalive    = 5
	wgpeerHandshake    = 6
	wgpeerRx           = 7
	wgpeerTx           = 8
	wgpeerAllowedIPs   = 9
	wgpeerFReplaceIPs  = 2

	wgallowedFamily = 1
	wgallowedAddr   = 2
	wgallowedCidr   = 3

	nlaFNested = 0x8000
	nlaTypeMsk = 0x3fff
)

var ne = binary.NativeEndian

func align4(n int) int { return (n + 3) &^ 3 }

type attrs []byte

func (a *attrs) add(typ uint16, data []byte) {
	l := 4 + len(data)
	b := make([]byte, align4(l))
	ne.PutUint16(b[0:], uint16(l))
	ne.PutUint16(b[2:], typ)
	copy(b[4:], data)
	*a = append(*a, b...)
}

func (a *attrs) u16(typ, v uint16) {
	b := make([]byte, 2)
	ne.PutUint16(b, v)
	a.add(typ, b)
}

func (a *attrs) u32(typ uint16, v uint32) {
	b := make([]byte, 4)
	ne.PutUint32(b, v)
	a.add(typ, b)
}

func (a *attrs) str(typ uint16, s string) { a.add(typ, append([]byte(s), 0)) }

func (a *attrs) nested(typ uint16, inner attrs) { a.add(typ|nlaFNested, inner) }

type attr struct {
	typ  uint16
	data []byte
}

func parseList(b []byte) []attr {
	var out []attr
	for len(b) >= 4 {
		l := int(ne.Uint16(b))
		if l < 4 || l > len(b) {
			break
		}
		out = append(out, attr{ne.Uint16(b[2:]) & nlaTypeMsk, b[4:l]})
		b = b[min(align4(l), len(b)):]
	}
	return out
}

func parseMap(b []byte) map[uint16][]byte {
	m := map[uint16][]byte{}
	for _, a := range parseList(b) {
		m[a.typ] = a.data
	}
	return m
}

// netlinkWait is how long one receive waits for the kernel, which answers at once:
// this only prevents a wait without end for an answer, with the locks of the
// manager held. It is not a limit for the whole request: a receive started again
// after a signal waits as long again, and the sending has no limit.
const netlinkWait = 5 * time.Second

type nlConn struct {
	fd  int
	seq uint32
}

func dialGenl() (*nlConn, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_GENERIC)
	if err != nil {
		return nil, err
	}
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	wait := syscall.NsecToTimeval(netlinkWait.Nanoseconds())
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &wait); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	return &nlConn{fd: fd}, nil
}

func (c *nlConn) close() { syscall.Close(c.fd) }

// replyError reads the code that starts an NLMSG_ERROR or NLMSG_DONE, 0
// for a success. A message without its code never counts as a success.
func replyError(data []byte) error {
	if len(data) < 4 {
		return fmt.Errorf("netlink reply cut short: %d bytes", len(data))
	}
	if code := int32(ne.Uint32(data)); code != 0 {
		return syscall.Errno(-code)
	}
	return nil
}

// request sends one generic netlink message and returns the payloads
// (after the genl header) of the replies.
func (c *nlConn) request(family, flags uint16, cmd uint8, payload attrs) ([][]byte, error) {
	c.seq++
	msg := make([]byte, 20+len(payload))
	ne.PutUint32(msg[0:], uint32(len(msg)))
	ne.PutUint16(msg[4:], family)
	ne.PutUint16(msg[6:], syscall.NLM_F_REQUEST|flags)
	ne.PutUint32(msg[8:], c.seq)
	msg[16] = cmd
	msg[17] = 1
	copy(msg[20:], payload)
	if err := syscall.Sendto(c.fd, msg, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return nil, err
	}
	var out [][]byte
	buf := make([]byte, 1<<16)
	limit := time.Now().Add(netlinkWait)
	for {
		n, _, err := syscall.Recvfrom(c.fd, buf, 0)
		if errors.Is(err, syscall.EINTR) && time.Now().Before(limit) {
			continue // with a time limit, a signal (the Go runtime sends some) ends the wait
		}
		if errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("no answer from the kernel, a receive waited %s: %w", netlinkWait, err)
		}
		if err != nil {
			return nil, err
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			if m.Header.Seq != c.seq {
				continue
			}
			switch m.Header.Type {
			case syscall.NLMSG_ERROR, syscall.NLMSG_DONE: // DONE: the end of a dump, or its failure
				if err := replyError(m.Data); err != nil {
					return nil, err
				}
				return out, nil
			default:
				if len(m.Data) >= 4 {
					out = append(out, m.Data[4:])
				}
				if m.Header.Flags&syscall.NLM_F_MULTI == 0 && flags&syscall.NLM_F_ACK == 0 {
					return out, nil
				}
			}
		}
	}
}

func (c *nlConn) wgFamily() (uint16, error) {
	var p attrs
	p.str(ctrlAttrFamilyName, "wireguard")
	msgs, err := c.request(genlIDCtrl, 0, ctrlCmdGetFamily, p)
	if err != nil {
		return 0, fmt.Errorf("wireguard netlink family: %w", err)
	}
	if len(msgs) == 0 {
		return 0, fmt.Errorf("wireguard netlink family: no reply")
	}
	id, ok := parseMap(msgs[0])[ctrlAttrFamilyID]
	if !ok || len(id) < 2 {
		return 0, fmt.Errorf("wireguard netlink family: no id")
	}
	return ne.Uint16(id), nil
}

func sockaddr4(ep netip.AddrPort) []byte {
	b := make([]byte, 16)
	ne.PutUint16(b[0:], syscall.AF_INET)
	binary.BigEndian.PutUint16(b[2:], ep.Port())
	a := ep.Addr().As4()
	copy(b[4:8], a[:])
	return b
}

// wgSet replaces the device's key and peers with one peer routing 0.0.0.0/0.
// fwmark marks the encrypted packets, so firewall rules can tell them apart
// from the apps' own traffic (they keep the app's socket owner). psk may be nil.
func wgSet(ifname string, priv, peerPub, psk []byte, ep netip.AddrPort, fwmark uint32) error {
	c, err := dialGenl()
	if err != nil {
		return err
	}
	defer c.close()
	return c.setDevice(ifname, priv, peerPub, psk, ep, fwmark)
}

// setDevice is wgSet on an open socket.
func (c *nlConn) setDevice(ifname string, priv, peerPub, psk []byte, ep netip.AddrPort, fwmark uint32) error {
	fam, err := c.wgFamily()
	if err != nil {
		return err
	}
	var ip attrs
	ip.u16(wgallowedFamily, syscall.AF_INET)
	ip.add(wgallowedAddr, []byte{0, 0, 0, 0})
	ip.add(wgallowedCidr, []byte{0})
	var allowed attrs
	allowed.nested(0, ip)

	var peer attrs
	peer.add(wgpeerPublicKey, peerPub)
	if len(psk) == 32 {
		peer.add(wgpeerPresharedKey, psk)
	}
	peer.u32(wgpeerFlags, wgpeerFReplaceIPs)
	peer.add(wgpeerEndpoint, sockaddr4(ep))
	peer.u16(wgpeerKeepalive, 25)
	peer.nested(wgpeerAllowedIPs, allowed)
	var peers attrs
	peers.nested(0, peer)

	var d attrs
	d.str(wgdeviceIfname, ifname)
	d.add(wgdevicePrivateKey, priv)
	d.u32(wgdeviceFlags, wgdeviceFReplace)
	d.u32(wgdeviceFwmark, fwmark)
	d.nested(wgdevicePeers, peers)
	if _, err := c.request(fam, syscall.NLM_F_ACK, wgCmdSetDevice, d); err != nil {
		return fmt.Errorf("set %s: %w", ifname, err)
	}
	return nil
}

type peerStatus struct {
	endpoint  string
	handshake time.Time
	rx, tx    uint64
}

func wgStatus(ifname string) ([]peerStatus, error) {
	c, err := dialGenl()
	if err != nil {
		return nil, err
	}
	defer c.close()
	return c.peers(ifname)
}

// peers is wgStatus on an open socket.
func (c *nlConn) peers(ifname string) ([]peerStatus, error) {
	fam, err := c.wgFamily()
	if err != nil {
		return nil, err
	}
	var p attrs
	p.str(wgdeviceIfname, ifname)
	msgs, err := c.request(fam, syscall.NLM_F_DUMP, wgCmdGetDevice, p)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", ifname, err)
	}
	var out []peerStatus
	for _, m := range msgs {
		for _, pa := range parseList(parseMap(m)[wgdevicePeers]) {
			pm := parseMap(pa.data)
			var s peerStatus
			if ep := pm[wgpeerEndpoint]; len(ep) >= 8 && ne.Uint16(ep) == syscall.AF_INET {
				s.endpoint = netip.AddrPortFrom(netip.AddrFrom4([4]byte(ep[4:8])), binary.BigEndian.Uint16(ep[2:])).String()
			}
			if hs := pm[wgpeerHandshake]; len(hs) >= 16 {
				if sec := int64(ne.Uint64(hs)); sec > 0 {
					s.handshake = time.Unix(sec, int64(ne.Uint64(hs[8:])))
				}
			}
			if v := pm[wgpeerRx]; len(v) >= 8 {
				s.rx = ne.Uint64(v)
			}
			if v := pm[wgpeerTx]; len(v) >= 8 {
				s.tx = ne.Uint64(v)
			}
			out = append(out, s)
		}
	}
	return out, nil
}
