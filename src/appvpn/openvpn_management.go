package appvpn

// The management socket of the OpenVPN client: the username and password go in,
// the state of the tunnel comes out.
//
// session reads one line at a time and has no input nor output. management feeds
// it from a socket. They guarantee that a line has a limit, that a silent or a
// strange client ends the tunnel instead of being waited for, that a password can
// never become a second command, and that no text of the client or of the server
// gets into an error: only our own words, for the causes we know.

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxManagementLine = 4 << 10 // the client writes 1280 bytes at most
	// managementSilence is longer than an attempt to connect; once connected,
	// the client counts its bytes every 2 s, even when idle.
	managementSilence = 35 * time.Second
	managementWrite   = 5 * time.Second
	// maxOpenVPNLogin is what the client keeps of a username or a password: it would
	// cut a longer one without a word.
	maxOpenVPNLogin = 127
	// openVPNMTU leaves room for the encryption in a packet of 1500 bytes.
	openVPNMTU = 1400
)

const (
	commandHoldRelease = "hold release"
	commandStop        = "signal SIGTERM" // the client tells the server first
)

// Why a client ended. errClientEnded is the usual one: the server did not answer,
// or the connection was lost. The others are not cured by another server.
var (
	errClientEnded = errors.New("the OpenVPN client ended")
	// errClientBroken: the client itself does not work here.
	errClientBroken = errors.New("the OpenVPN client cannot work")
	// errServerCompresses: its packets can't be read, however long we wait.
	errServerCompresses = clientEnded("the server uses compression")
	errPublicAddress    = errors.New("the server gave a public address")
	// errSecondFactor: the server wants a code besides the password.
	errSecondFactor = errors.New("the server asks for a second factor")
	// errServerRefusedLogin is not errLoginRefused, which waits an hour: a server
	// answers the same when the account has too many connections.
	errServerRefusedLogin = fmt.Errorf("the server refused the user name or password: %w", ErrBadCredentials)
	// errLoginUnusable is for the sign-in.
	errLoginUnusable = fmt.Errorf("a user name or password that OpenVPN cannot use: %w", ErrBadCredentials)
)

func clientEnded(reason string) error  { return fmt.Errorf("%w: %s", errClientEnded, reason) }
func clientBroken(reason string) error { return fmt.Errorf("%w: %s", errClientBroken, reason) }

// compressedPacket starts the line that the client prints for each packet that
// the server compressed. It drops them, and stays connected.
const compressedPacket = "Bad compression stub"

// clientFailures finds a cause in what the client says, in this order.
var clientFailures = []struct {
	text string
	err  error
}{
	{"Options error", clientBroken("it refuses its configuration")},
	{"Cannot ioctl TUNSETIFF", clientBroken("the interface cannot be opened")},
	{"Cannot open TUN", clientBroken("the interface cannot be opened")},
	{"certificate has expired", clientEnded("the certificate of the server has expired")},
	{"VERIFY ERROR", clientEnded("the certificate of the server is not accepted")},
	{"VERIFY KU ERROR", clientEnded("the certificate of the server is not accepted")},
	{"VERIFY EKU ERROR", clientEnded("the certificate of the server is not accepted")},
	{"VERIFY X509NAME ERROR", clientEnded("the certificate of the server has another name")},
	{compressedPacket, errServerCompresses},
	{"Pushed option rejected by filter", errServerCompresses},
	{"Connection refused", clientEnded("the server refused the connection")},
	{"connection-reset", clientEnded("the server closed the connection")},
	{"ping-restart", clientEnded("the server stopped answering")},
	{"no-push-reply", clientEnded("the server gave no settings")},
	{"server-pushed", clientEnded("the server ended the session")},
	{"remote-exit", clientEnded("the server ended the session")},
	{"network-unreachable", clientEnded("the network is unreachable")},
	{"TLS key negotiation failed", clientEnded("no answer")},
	{"server_poll", clientEnded("no answer")},
	{"TLS handshake failed", clientEnded("the TLS handshake failed")},
	{"tls-error", clientEnded("the TLS handshake failed")},
}

// clientFailure is the cause that some output of the client tells, nil when it is
// not one we know. For its standard output too.
func clientFailure(output string) error {
	for _, f := range clientFailures {
		if strings.Contains(output, f.text) {
			return f.err
		}
	}
	return nil
}

// checkLogin refuses what the client would cut or take for a second command.
func checkLogin(username, password string) error {
	if username == "" || password == "" {
		return errLoginMissing
	}
	for _, s := range []string{username, password} {
		if len(s) > maxOpenVPNLogin || hasControl(s) {
			return errLoginUnusable
		}
	}
	return nil
}

// tunnelLink is what the server gives for the interface.
type tunnelLink struct {
	address, dns netip.Addr
	mtu          int
}

// newTunnelLink checks what the server gave, as for the other providers. dns is in
// the order of the server; none usable: fallbackDNS.
func newTunnelLink(address netip.Addr, dns []netip.Addr, mtu int, own ownNetworks) (tunnelLink, error) {
	if !address.Is4() || checkHost(address) != nil {
		return tunnelLink{}, clientEnded("the server gave no usable address")
	}
	if own.reach(address) {
		return tunnelLink{}, fmt.Errorf("%w: %w", errClientEnded, errOwnNetwork)
	}
	// The address of a server of the internet: the NAS would take for itself all
	// that every program sends to it.
	if !address.IsPrivate() && !sharedAddresses.Contains(address) {
		return tunnelLink{}, fmt.Errorf("%w: %w", errClientEnded, errPublicAddress)
	}
	link := tunnelLink{address: address, dns: own.tunnelDNS(append(dns, netip.MustParseAddr(fallbackDNS)), address), mtu: openVPNMTU}
	if !link.dns.IsValid() {
		return tunnelLink{}, fmt.Errorf("%w: its DNS: %w", errClientEnded, errOwnNetwork)
	}
	if mtu >= minMTU && mtu < openVPNMTU {
		link.mtu = mtu
	}
	return link, nil
}

// health tells when the tunnel last showed that it works: something came in, or
// nothing went out since, so that nothing was expected.
type health struct {
	in, outThen uint64
	alive       time.Time
}

func (h *health) bytes(in, out uint64, now time.Time) {
	if in > h.in {
		h.in, h.outThen, h.alive = in, out, now
	} else if out == h.outThen {
		h.alive = now
	}
}

// maxServerDNS is how many DNS servers are looked at.
const maxServerDNS = 16

// session follows one client, line by line.
type session struct {
	username, password string
	networks           func() (ownNetworks, error)

	inUp, up bool // the settings are being given; they were given
	address  netip.Addr
	local    netip.Addr // the same address, among the settings
	dns      map[int]netip.Addr
	mtu      int

	connected bool // link is known
	link      tunnelLink
	health    health
	ended     error // the first cause
}

// newSession takes the login, both empty when the file needs none. networks are
// those of the NAS, read once the server gave an address.
func newSession(username, password string, networks func() (ownNetworks, error)) (*session, error) {
	if username != "" || password != "" {
		if err := checkLogin(username, password); err != nil {
			return nil, err
		}
	}
	return &session{username: username, password: password, networks: networks, dns: map[int]netip.Addr{}}, nil
}

// start has the first commands. The client waits for the release of the hold, so
// no state is missed.
func (s *session) start() []string { return []string{"state on", "bytecount 2"} }

// end keeps the first cause and stops the client.
func (s *session) end(err error) []string {
	if s.ended != nil {
		return nil
	}
	s.ended = err
	return []string{commandStop}
}

// line takes a line of the client, without its line break, and returns the
// commands to answer. Lines it does not know are ignored.
func (s *session) line(text string, now time.Time) []string {
	kind, rest, ok := strings.Cut(text, ":")
	if !ok || s.ended != nil {
		return nil
	}
	switch kind {
	case ">HOLD":
		return []string{commandHoldRelease}
	case ">PASSWORD":
		return s.passwordLine(rest)
	case ">UPDOWN":
		return s.upDownLine(rest, now)
	case ">STATE":
		return s.stateLine(rest, now)
	case ">BYTECOUNT":
		in, out, _ := strings.Cut(rest, ",")
		i, err := strconv.ParseUint(in, 10, 64)
		o, oerr := strconv.ParseUint(out, 10, 64)
		if s.connected && err == nil && oerr == nil {
			s.health.bytes(i, o, now)
		}
	case ">FATAL":
		if err := clientFailure(rest); err != nil {
			return s.end(err)
		}
		return s.end(clientEnded("fatal error"))
	}
	return nil
}

func (s *session) passwordLine(text string) []string {
	const need, failed = "Need 'Auth' username/password", "Verification Failed: "
	switch {
	case text == need && s.username == "":
		return s.end(errLoginMissing)
	case text == need:
		return []string{`username "Auth" ` + quoteOpenVPN(s.username), `password "Auth" ` + quoteOpenVPN(s.password)}
	case strings.HasPrefix(text, need): // " SC:": with a code
		return s.end(errSecondFactor)
	case strings.HasPrefix(text, "Need "): // for a key, which the parser refuses
		return s.end(clientBroken("it asks for the password of a key"))
	case strings.HasPrefix(text, failed):
		// 'Auth', or 'Auth' ['reason']. The reason comes from the server.
		reason := strings.TrimPrefix(text, failed)
		if _, r, ok := strings.Cut(reason, "['"); ok {
			reason = r
		}
		switch {
		case s.connected: // the end of a session gives this too
			return s.end(clientEnded("the server ended the session"))
		case strings.HasPrefix(reason, "TEMP"):
			return s.end(clientEnded("the server refuses connections for now"))
		case strings.HasPrefix(reason, "CRV1:"):
			return s.end(errSecondFactor)
		}
		return s.end(errServerRefusedLogin)
	}
	return nil // Auth-Token is a secret
}

func (s *session) upDownLine(text string, now time.Time) []string {
	switch text {
	case "UP":
		if s.up || s.inUp {
			return s.end(clientEnded("the server changed the settings of the tunnel"))
		}
		s.inUp = true
		return nil
	case "DOWN": // comes before the cause, which only the output of the client tells
		return s.end(clientEnded("the tunnel went down"))
	case "ENV,END":
		if !s.inUp {
			return nil
		}
		s.inUp, s.up = false, true
		return s.complete(now)
	}
	setting, ok := strings.CutPrefix(text, "ENV,")
	if !ok || !s.inUp {
		return nil
	}
	name, value, _ := strings.Cut(setting, "=")
	switch name {
	case "ifconfig_local":
		s.local, _ = netip.ParseAddr(value)
	case "tun_mtu":
		s.mtu, _ = strconv.Atoi(value)
	default:
		// The client gives them in the reverse order: only the number counts.
		n, err := strconv.Atoi(strings.TrimPrefix(name, "foreign_option_"))
		dns, ok := strings.CutPrefix(value, "dhcp-option DNS ")
		if !strings.HasPrefix(name, "foreign_option_") || err != nil || !ok || n < 1 || n > maxServerDNS {
			return nil
		}
		if a, err := netip.ParseAddr(strings.TrimSpace(dns)); err == nil {
			s.dns[n] = a
		}
	}
	return nil
}

// stateLine reads "time,name,detail,address of the tunnel,server,...". What
// follows holds the home address: it is not looked at.
func (s *session) stateLine(text string, now time.Time) []string {
	f := strings.SplitN(text, ",", 5)
	if len(f) < 3 {
		return nil
	}
	switch f[1] {
	case "CONNECTED":
		if s.address.IsValid() {
			return s.end(clientEnded("it connected again"))
		}
		if f[2] != "SUCCESS" || len(f) < 4 {
			return s.end(clientEnded("it connected with errors"))
		}
		a, err := netip.ParseAddr(f[3])
		if err != nil {
			return s.end(clientEnded("the server gave no usable address"))
		}
		s.address = a
		return s.complete(now)
	case "RECONNECTING", "EXITING":
		if err := clientFailure(f[2]); err != nil {
			return s.end(err)
		}
		if f[1] == "RECONNECTING" { // never asked for: see remap-usr1
			return s.end(clientEnded("the connection was lost"))
		}
	}
	return nil
}

// complete has the tunnel ready once the client is connected and gave all its
// settings, in any order.
func (s *session) complete(now time.Time) []string {
	if !s.up || !s.address.IsValid() {
		return nil
	}
	if s.local.IsValid() && s.local != s.address {
		return s.end(clientEnded("the server gave two addresses"))
	}
	own, err := s.networks()
	if err != nil {
		return s.end(clientEnded("the addresses of the NAS cannot be read"))
	}
	var dns []netip.Addr
	for n := 1; n <= maxServerDNS; n++ {
		if a, ok := s.dns[n]; ok {
			dns = append(dns, a)
		}
	}
	if s.link, err = newTunnelLink(s.address, dns, s.mtu, own); err != nil {
		return s.end(err)
	}
	s.connected, s.health.alive = true, now
	return nil
}

// managementState is a copy of what the session knows.
type managementState struct {
	connected bool       // link is known
	link      tunnelLink // kept once the client ended
	alive     time.Time  // see health; zero before connected
	ended     error      // nil while the client runs
}

// management is the socket of a client that runs.
type management struct {
	conn  net.Conn
	done  chan struct{} // closed when the client left the socket
	write sync.Mutex
	mu    sync.Mutex // for session
	s     *session
}

// serveManagement talks to the client on conn until it leaves. The caller has
// checked who is at the other end. Closing conn ends the client too.
func serveManagement(conn net.Conn, s *session) *management {
	return serveManagementFor(conn, s, managementSilence)
}

func serveManagementFor(conn net.Conn, s *session, silence time.Duration) *management {
	m := &management{conn: conn, s: s, done: make(chan struct{})}
	go func() {
		defer close(m.done)
		defer conn.Close()
		err := m.serve(silence)
		m.mu.Lock()
		defer m.mu.Unlock()
		s.end(err)
	}()
	return m
}

func (m *management) serve(silence time.Duration) error {
	if err := m.send(m.s.start()); err != nil {
		return err
	}
	r := bufio.NewReaderSize(m.conn, maxManagementLine)
	for {
		if err := m.conn.SetReadDeadline(time.Now().Add(silence)); err != nil {
			return errClientEnded
		}
		line, err := r.ReadSlice('\n')
		var timeout net.Error
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			return clientEnded("a line far too long")
		case errors.As(err, &timeout) && timeout.Timeout():
			return clientEnded("it does not answer any more")
		case err != nil:
			return errClientEnded
		}
		m.mu.Lock()
		reply := m.s.line(strings.TrimRight(string(line), "\r\n"), time.Now())
		m.mu.Unlock()
		if err := m.send(reply); err != nil {
			return err
		}
	}
}

func (m *management) send(commands []string) error {
	if len(commands) == 0 {
		return nil
	}
	m.write.Lock()
	defer m.write.Unlock()
	if err := m.conn.SetWriteDeadline(time.Now().Add(managementWrite)); err != nil {
		return errClientEnded
	}
	if _, err := m.conn.Write([]byte(strings.Join(commands, "\n") + "\n")); err != nil {
		return errClientEnded // the error itself has the path of the socket
	}
	return nil
}

// end ends the session for a cause that the socket does not tell. The caller
// stops the client.
func (m *management) end(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.s.end(err)
}

func (m *management) state() managementState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return managementState{m.s.connected, m.s.link, m.s.health.alive, m.s.ended}
}

// stop asks the client to end, which it tells the server. done says when it left
// the socket; the caller kills one that takes too long.
func (m *management) stop() error { return m.send([]string{commandStop}) }
