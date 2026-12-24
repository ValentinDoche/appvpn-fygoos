package appvpn

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
)

// socketFiles list the sockets of the NAS with their users.
var socketFiles = [...]struct{ proto, path string }{
	{"tcp", "/proc/net/tcp"}, {"tcp", "/proc/net/tcp6"}, {"udp", "/proc/net/udp"}, {"udp", "/proc/net/udp6"},
}

// listener is a socket that anyone can send to.
type listener struct {
	proto string // tcp or udp
	addr  netip.AddrPort
	uid   int
}

// States of a socket: a TCP one that accepts connections, and a UDP one that
// is not bound to one peer.
const (
	tcpListening = "0A"
	udpOpen      = "07"
)

// parseListeners reads one of socketFiles. A line that it cannot read is an error:
// a socket must not be missed.
func parseListeners(proto, text string) ([]listener, error) {
	want := tcpListening
	if proto == "udp" {
		want = udpOpen
	}
	var res []listener
	for i, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) == 0 {
			continue // the titles
		}
		if len(f) < 8 {
			return nil, fmt.Errorf("sockets: a line of %d fields", len(f))
		}
		if f[3] != want {
			continue
		}
		addr, err := parseSocketAddr(f[1])
		uid, uerr := strconv.Atoi(f[7])
		if err := errors.Join(err, uerr); err != nil {
			return nil, fmt.Errorf("sockets: %w", err)
		}
		res = append(res, listener{proto, addr, uid})
	}
	return res, nil
}

// parseSocketAddr reads "0100007F:1F90", 127.0.0.1:8080: each word of 32 bits is
// in the order of the processor, little-endian on all those we have.
func parseSocketAddr(s string) (netip.AddrPort, error) {
	host, port, _ := strings.Cut(s, ":")
	b, err := hex.DecodeString(host)
	p, perr := strconv.ParseUint(port, 16, 16)
	if err := errors.Join(err, perr); err != nil {
		return netip.AddrPort{}, err
	}
	if len(b) != 4 && len(b) != 16 {
		return netip.AddrPort{}, fmt.Errorf("an address of %d bytes", len(b))
	}
	for word := b; len(word) > 0; word = word[4:] {
		binary.BigEndian.PutUint32(word, binary.LittleEndian.Uint32(word))
	}
	addr, _ := netip.AddrFromSlice(b)
	return netip.AddrPortFrom(addr.Unmap(), uint16(p)), nil
}

// readListeners lists the listening sockets of the NAS. A family that the kernel
// does not have is left out.
func readListeners() ([]listener, error) {
	var res []listener
	for _, file := range socketFiles {
		data, err := os.ReadFile(file.path)
		if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(file.path, "6") {
			continue
		}
		if err != nil {
			return nil, err
		}
		list, err := parseListeners(file.proto, string(data))
		if err != nil {
			return nil, err
		}
		res = append(res, list...)
	}
	return res, nil
}

// receives reports whether what is sent to this address of the NAS may reach the
// socket. An IPv6 socket for every address may also take IPv4: counted.
func (l listener) receives(addr netip.AddrPort) bool {
	return l.addr.Port() == addr.Port() && (l.addr.Addr() == addr.Addr() || l.addr.Addr().IsUnspecified())
}

// portUse is who listens on the forwarded port.
type portUse struct {
	tcp, udp bool // a chosen app listens there, on the tunnel's address
	uid      int  // of this app, 0 for none
	foreign  bool // another program uses this port, on any address
}

// usersOf tells who listens on this port, for the users of the chosen apps.
func usersOf(list []listener, addr netip.AddrPort, chosen []int) (use portUse) {
	for _, l := range list {
		switch {
		case l.addr.Port() != addr.Port():
		case !slices.Contains(chosen, l.uid):
			use.foreign = true
		case l.receives(addr):
			use.uid = l.uid
			use.tcp = use.tcp || l.proto == "tcp"
			use.udp = use.udp || l.proto == "udp"
		}
	}
	return use
}

// open is what may enter for this port: nothing while another program uses it.
func (u portUse) open(port uint16) openPort {
	if u.foreign || !u.tcp && !u.udp {
		return openPort{}
	}
	return openPort{port: port, tcp: u.tcp, udp: u.udp}
}

// canTake reports whether a new port may be used: nobody listens on it, or a
// chosen app does, with UDP too: with TCP alone, it may be its web interface.
func canTake(list []listener, port uint16, chosen []int) bool {
	tcp, udp := false, false
	for _, l := range list {
		if l.addr.Port() != port {
			continue
		}
		if !slices.Contains(chosen, l.uid) {
			return false
		}
		tcp, udp = tcp || l.proto == "tcp", udp || l.proto == "udp"
	}
	return udp || !tcp
}
