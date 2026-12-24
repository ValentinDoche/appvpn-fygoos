package appvpn

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func noNetworks() (ownNetworks, error) { return nil, nil }

func homeNetwork() (ownNetworks, error) {
	return ownNetworks{netip.MustParsePrefix("192.168.1.10/24")}, nil
}

func newTestSession(t *testing.T) *session {
	t.Helper()
	s, err := newSession("bob", "secret", homeNetwork)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// play gives the lines to s and returns all its answers.
func play(s *session, lines ...string) []string {
	var res []string
	for _, l := range lines {
		res = append(res, s.line(l, time.Unix(1000, 0))...)
	}
	return res
}

// Written from management-notes.txt and manage.c of 2.6.24, then compared with what
// the client says: the settings do come in the reverse order.
var (
	upLines = []string{">UPDOWN:UP", ">UPDOWN:ENV,foreign_option_2=dhcp-option DNS 10.8.0.3", ">UPDOWN:ENV,foreign_option_1=dhcp-option DNS 10.8.0.1",
		">UPDOWN:ENV,route_vpn_gateway=10.8.0.1", ">UPDOWN:ENV,ifconfig_netmask=255.255.255.0", ">UPDOWN:ENV,ifconfig_local=10.8.0.6",
		">UPDOWN:ENV,tun_mtu=1500", ">UPDOWN:ENV,dev=appvpn0", ">UPDOWN:ENV,END"}
	connectedLine = ">STATE:1766577600,CONNECTED,SUCCESS,10.8.0.6,203.0.113.7,1195,192.168.1.10,41234"
	loginLines    = []string{">INFO:OpenVPN Management Interface Version 5 -- type 'help' for more info", ">HOLD:Waiting for hold release:0",
		"SUCCESS: real-time state notification set to ON", "SUCCESS: bytecount interval changed", "SUCCESS: hold release succeeded",
		">PASSWORD:Need 'Auth' username/password", "SUCCESS: 'Auth' username entered, but not yet verified", "SUCCESS: 'Auth' password entered, but not yet verified",
		">STATE:1766577598,WAIT,,,,,,", ">STATE:1766577598,AUTH,,,,,,", ">STATE:1766577599,GET_CONFIG,,,,,,", ">PASSWORD:Auth-Token:SESS_ID_abc"}
)

func connectedLines() []string { return slices.Concat(loginLines, upLines, []string{connectedLine}) }

func TestAClientConnectsAndGivesTheLinkOfTheServer(t *testing.T) {
	s := newTestSession(t)
	got := play(s, connectedLines()...)
	if want := []string{"hold release", `username "Auth" "bob"`, `password "Auth" "secret"`}; !slices.Equal(got, want) {
		t.Errorf("answers %q, want %q", got, want)
	}
	want := tunnelLink{netip.MustParseAddr("10.8.0.6"), netip.MustParseAddr("10.8.0.1"), openVPNMTU}
	if !s.connected || s.link != want || s.ended != nil || !s.health.alive.Equal(time.Unix(1000, 0)) {
		t.Errorf("connected %v, link %+v, ended %v, alive %v", s.connected, s.link, s.ended, s.health.alive)
	}
}

func TestTheSettingsAndTheConnectionMayComeInAnyOrder(t *testing.T) {
	s := newTestSession(t)
	play(s, connectedLine)
	if s.connected || s.ended != nil {
		t.Fatalf("connected %v before the settings, ended %v", s.connected, s.ended)
	}
	play(s, upLines[:4]...)
	if s.connected {
		t.Fatal("connected with half of the settings")
	}
	play(s, upLines[4:]...)
	if !s.connected || s.link.dns.String() != "10.8.0.1" {
		t.Errorf("connected %v, link %+v, ended %v", s.connected, s.link, s.ended)
	}
}

func TestWhatTheServerGivesIsChecked(t *testing.T) {
	up := func(env ...string) []string {
		lines := []string{">UPDOWN:UP"}
		for _, e := range env {
			lines = append(lines, ">UPDOWN:ENV,"+e)
		}
		return append(lines, ">UPDOWN:ENV,END")
	}
	connected := func(address string) string { return ">STATE:1,CONNECTED,SUCCESS," + address + ",203.0.113.7,1195,," }
	for name, c := range map[string]struct {
		lines []string
		link  string // address dns mtu, or the error
	}{
		"nothing but the address": {append(up(), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1400"},
		"low mtu":                 {append(up("tun_mtu=1300"), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1300"},
		"too low mtu":             {append(up("tun_mtu=68"), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1400"},
		"mtu not a number":        {append(up("tun_mtu=1e3"), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1400"},
		"dns of the NAS": {append(up("foreign_option_1=dhcp-option DNS 192.168.1.10", "foreign_option_2=dhcp-option DNS 10.8.0.1"), connected("10.8.0.6")),
			"10.8.0.6 10.8.0.1 1400"},
		"dns that is the tunnel": {append(up("foreign_option_1=dhcp-option DNS 10.8.0.6", "foreign_option_2=dhcp-option DNS 10.8.0.1"), connected("10.8.0.6")),
			"10.8.0.6 10.8.0.1 1400"},
		"only the tunnel as dns": {append(up("foreign_option_1=dhcp-option DNS 10.8.0.6"), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1400"},
		"shared address":         {append(up(), connected("100.64.0.6")), "100.64.0.6 1.1.1.1 1400"},
		"public address":         {append(up(), connected("103.86.96.100")), errPublicAddress.Error()},
		"link-local address":     {append(up(), connected("169.254.0.6")), errPublicAddress.Error()},
		"beside a shared one":    {append(up(), connected("100.128.0.6")), errPublicAddress.Error()},
		"unusable dns": {append(up("foreign_option_1=dhcp-option DNS 127.0.0.1", "foreign_option_2=dhcp-option DNS fd00::1", "foreign_option_3=dhcp-option DNS x",
			"foreign_option_4=dhcp-option DOMAIN 9.9.9.9", "foreign_option_x=dhcp-option DNS 9.9.9.9", "foreign_option_-1=dhcp-option DNS 9.9.9.9",
			"foreign_option_99=dhcp-option DNS 9.9.9.9", "dns=dhcp-option DNS 9.9.9.9"), connected("10.8.0.6")), "10.8.0.6 1.1.1.1 1400"},
		"settings outside": {append([]string{">UPDOWN:ENV,foreign_option_1=dhcp-option DNS 9.9.9.9"}, append(up(), ">UPDOWN:ENV,foreign_option_1=dhcp-option DNS 9.9.9.9", connected("10.8.0.6"))...),
			"10.8.0.6 1.1.1.1 1400"},
		"home address":    {append(up(), connected("192.168.1.77")), errOwnNetwork.Error()},
		"loopback":        {append(up(), connected("127.0.0.1")), "the server gave no usable address"},
		"IPv6":            {append(up(), connected("fd00::6")), "the server gave no usable address"},
		"no address":      {append(up(), connected("")), "the server gave no usable address"},
		"two addresses":   {append(up("ifconfig_local=10.8.0.7"), connected("10.8.0.6")), "the server gave two addresses"},
		"with errors":     {append(up(), ">STATE:1,CONNECTED,ERROR,10.8.0.6,203.0.113.7,1195,,"), "it connected with errors"},
		"cut short":       {append(up(), ">STATE:1,CONNECTED,SUCCESS"), "it connected with errors"},
		"END without UP":  {[]string{">UPDOWN:ENV,END", connected("10.8.0.6")}, "not connected"},
		"never connected": {up(), "not connected"},
	} {
		s := newTestSession(t)
		answers := play(s, c.lines...)
		got := "not connected"
		switch {
		case s.ended != nil:
			got = strings.TrimPrefix(s.ended.Error(), errClientEnded.Error()+": ")
			if !slices.Equal(answers, []string{commandStop}) || s.connected || !errors.Is(s.ended, errClientEnded) {
				t.Errorf("%s: answers %q, connected %v, %v", name, answers, s.connected, s.ended)
			}
		case s.connected:
			got = s.link.address.String() + " " + s.link.dns.String() + " " + map[int]string{1300: "1300", 1400: "1400"}[s.link.mtu]
		}
		if got != c.link {
			t.Errorf("%s: %s, want %s", name, got, c.link)
		}
	}
	s, _ := newSession("", "", func() (ownNetworks, error) { return nil, errors.New("netlink") })
	if play(s, append(up(), connected("10.8.0.6"))...); s.connected || !errors.Is(s.ended, errClientEnded) {
		t.Errorf("networks not read: connected %v, ended %v", s.connected, s.ended)
	}
}

func TestTheEndOfAClientHasItsCause(t *testing.T) {
	const refused = ">PASSWORD:Verification Failed: 'Auth'"
	for name, c := range map[string]struct {
		line          string
		before, after error // connected or not
	}{
		"login refused":      {refused, errServerRefusedLogin, errClientEnded},
		"with a reason":      {refused + " ['bad password s3cr3t']", errServerRefusedLogin, errClientEnded},
		"for now":            {refused + " ['TEMP[backoff 42,advance no]:s3cr3t']", errClientEnded, errClientEnded},
		"dynamic challenge":  {refused + " ['CRV1:R,E:abc:Y3Ix:s3cr3t']", errSecondFactor, errClientEnded},
		"another form":       {">PASSWORD:Verification Failed: ['CRV1:R,E:abc:Y3Ix:s3cr3t']", errSecondFactor, errClientEnded},
		"static challenge":   {">PASSWORD:Need 'Auth' username/password SC:1,s3cr3t", errSecondFactor, errSecondFactor},
		"key with password":  {">PASSWORD:Need 'Private Key' password", errClientBroken, errClientBroken},
		"fatal, unknown":     {">FATAL:s3cr3t", errClientEnded, errClientEnded},
		"fatal, interface":   {">FATAL:ERROR: Cannot ioctl TUNSETIFF appvpn0: Operation not permitted (errno=1)", errClientBroken, errClientBroken},
		"reconnecting":       {">STATE:1,RECONNECTING,s3cr3t,,,,,", errClientEnded, errClientEnded},
		"exiting, ping":      {">STATE:1,EXITING,ping-restart,,,,,", errClientEnded, errClientEnded},
		"exiting, tls":       {">STATE:1,EXITING,tls-error,,,,,", errClientEnded, errClientEnded},
		"the interface down": {">UPDOWN:DOWN", errClientEnded, errClientEnded},
	} {
		for when, want := range map[string]error{"before": c.before, "after": c.after} {
			s := newTestSession(t)
			if when == "after" {
				play(s, connectedLines()...)
			}
			if got := play(s, c.line); !slices.Equal(got, []string{commandStop}) {
				t.Errorf("%s, %s: answers %q", name, when, got)
			}
			if !errors.Is(s.ended, want) || errors.Is(s.ended, ErrBadCredentials) != errors.Is(want, errServerRefusedLogin) || strings.Contains(s.ended.Error(), "s3cr3t") {
				t.Errorf("%s, %s: %v, want %v", name, when, s.ended, want)
			}
			first := s.ended
			if got := play(s, append(connectedLines(), refused)...); len(got) != 0 || !errors.Is(s.ended, first) {
				t.Errorf("%s, %s: goes on with %q, %v", name, when, got, s.ended)
			}
		}
	}
	s := newTestSession(t)
	if play(s, ">STATE:1,EXITING,SIGTERM,,,,,"); s.ended != nil {
		t.Errorf("an exit without a known cause waits for the end of the socket: %v", s.ended)
	}
}

func TestChangedSettingsEndTheTunnel(t *testing.T) {
	for name, line := range map[string]string{"second UP": ">UPDOWN:UP", "connected again": connectedLine} {
		s := newTestSession(t)
		play(s, connectedLines()...)
		if play(s, line); !errors.Is(s.ended, errClientEnded) {
			t.Errorf("%s: %v", name, s.ended)
		}
	}
}

func TestLinesThatAreNotKnownChangeNothing(t *testing.T) {
	for _, line := range []string{"", ":", ">", ">:", "PASSWORD:Need 'Auth' username/password", ">PASSWORD:", ">PASSWORD:Auth-Token:x", " >HOLD:x", ">LOG:1,,FATAL:x",
		">STATE:", ">STATE:,", ">STATE:1,,", ">STATE:1,connected,SUCCESS,10.8.0.6", ">BYTECOUNT:", ">BYTECOUNT:1", ">BYTECOUNT:-1,2", ">BYTECOUNT:1,2", ">BYTECOUNT:99999999999999999999999,1",
		">UPDOWN:", ">UPDOWN:up", ">UPDOWN:ENV,", ">UPDOWN:ENV,END ", ">UPDOWN:ENV,ifconfig_local", ">CLIENT:ENV,x", ">INFOMSG:OPEN_URL:https://x.example", ">NEED-OK:x", "\xff\xfe"} {
		s := newTestSession(t)
		if got := play(s, line); len(got) != 0 || s.ended != nil || s.connected || !s.health.alive.IsZero() {
			t.Errorf("%q: %q, %v", line, got, s.ended)
		}
	}
}

func TestALoginIsWrittenAsOneCommandEach(t *testing.T) {
	all := ""
	for c := byte(' '); c < 0x7f; c++ {
		all += string(rune(c))
	}
	for _, password := range []string{all, `\`, `"`, `\"`, `x" "y`, `x"; signal SIGHUP "`, " ", "' '", "# no comment", "p\u00e4ss\u20ac", "[[BLANK]", strings.Repeat(`"`, maxOpenVPNLogin)} {
		s, err := newSession(password, password, noNetworks)
		if err != nil {
			t.Fatalf("%q: %v", password, err)
		}
		// Asked again when the keys are renewed.
		for range 2 {
			got := s.line(">PASSWORD:Need 'Auth' username/password", time.Now())
			if len(got) != 2 {
				t.Fatalf("%q: %q", password, got)
			}
			for i, command := range []string{"username", "password"} {
				words, err := splitOption(got[i])
				if err != nil || !slices.Equal(words, []string{command, "Auth", password}) || strings.ContainsAny(got[i], "\r\n") || len(got[i]) >= 1023 {
					t.Errorf("%q: %q read as %q, %v", password, got[i], words, err)
				}
			}
		}
	}
	for _, bad := range []string{"a\nsignal SIGHUP", "a\r", "a\x00", "\x1b", "\x7f", strings.Repeat("a", maxOpenVPNLogin+1), strings.Repeat("\u20ac", 43)} {
		for _, login := range [][2]string{{bad, "x"}, {"x", bad}} {
			if _, err := newSession(login[0], login[1], noNetworks); !errors.Is(err, errLoginUnusable) {
				t.Errorf("%q: %v", login, err)
			}
		}
	}
	for _, login := range [][2]string{{"", "x"}, {"x", ""}} {
		if _, err := newSession(login[0], login[1], noNetworks); !errors.Is(err, errLoginMissing) {
			t.Errorf("%q: %v", login, err)
		}
	}
	s, _ := newSession("", "", noNetworks)
	if play(s, ">PASSWORD:Need 'Auth' username/password"); !errors.Is(s.ended, errLoginMissing) {
		t.Errorf("a login asked for a file without one: %v", s.ended)
	}
}

func TestATunnelIsAliveWhileNothingWaitsForAnAnswer(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(int64(s), 0) }
	var h health
	for i, c := range []struct {
		in, out uint64
		alive   int // the second it was last alive, at second i
	}{
		{100, 100, 0}, {100, 100, 1}, {100, 200, 1}, {100, 200, 1}, {100, 300, 1}, {101, 300, 5}, {101, 300, 6}, {101, 400, 6}, {50, 400, 6}, {102, 500, 9},
	} {
		if h.bytes(c.in, c.out, at(i)); !h.alive.Equal(at(c.alive)) {
			t.Errorf("second %d: alive at %d, want %d", i, h.alive.Unix(), c.alive)
		}
	}
	s := newTestSession(t)
	play(s, connectedLines()...)
	s.line(">BYTECOUNT:10,20", at(2000))
	if !s.health.alive.Equal(at(2000)) {
		t.Errorf("alive %v", s.health.alive)
	}
}

func TestTheOutputOfTheClientGivesACauseInOurWords(t *testing.T) {
	for output, want := range map[string]error{
		"Options error: Unrecognized option or missing or extra parameter(s) in [CMD-LINE]:1: s3cr3t (2.6.24)":                                errClientBroken,
		"TLS Error: TLS key negotiation failed to occur within 25 seconds (check your network connectivity)\nTLS Error: TLS handshake failed": errClientEnded,
		"VERIFY ERROR: depth=1, error=certificate has expired: CN=s3cr3t, serial=1":                                                           errClientEnded,
		"VERIFY X509NAME ERROR: CN=s3cr3t, must be s3cr3t":                                                                                    errClientEnded, "Bad compression stub decompression header byte: 102": errClientEnded,
	} {
		if err := clientFailure(output); !errors.Is(err, want) || strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("%s: %v", output, err)
		}
	}
	if err := clientFailure("Initialization Sequence Completed"); err != nil {
		t.Error(err)
	}
}

// fakeClient is the other end of a management socket, played by the test.
type fakeClient struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func (f *fakeClient) say(lines ...string) {
	f.t.Helper()
	if _, err := io.WriteString(f.conn, strings.Join(lines, "\r\n")+"\r\n"); err != nil {
		f.t.Error(err)
	}
}

func (f *fakeClient) expect(lines ...string) {
	f.t.Helper()
	for _, want := range lines {
		f.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		if got, err := f.r.ReadString('\n'); got != want+"\n" {
			f.t.Fatalf("command %q, %v, want %q", got, err, want)
		}
	}
}

// startManagement serves s on a real socket: a unix one, but on Windows, where
// they do not work in every folder.
func startManagement(t *testing.T, s *session, silence time.Duration) (*management, *fakeClient) {
	t.Helper()
	network, address := "tcp", "127.0.0.1:0"
	if runtime.GOOS != "windows" {
		dir, err := os.MkdirTemp("", "ovpn") // t.TempDir has a longer path than a socket may have
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		network, address = "unix", filepath.Join(dir, "m")
	}
	l, err := net.Listen(network, address)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	client, err := net.Dial(network, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	m := serveManagementFor(conn, s, silence)
	t.Cleanup(func() {
		client.Close()
		conn.Close()
		m.wait(t)
	})
	return m, &fakeClient{t, client, bufio.NewReader(client)}
}

func (m *management) wait(t *testing.T) {
	t.Helper()
	select {
	case <-m.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the client was not seen")
	}
}

// eventually waits for something that another goroutine does.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never %s", what)
		}
	}
}

func TestAClientIsFollowedOnItsSocketUntilItIsStopped(t *testing.T) {
	m, f := startManagement(t, newTestSession(t), managementSilence)
	f.expect("state on", "bytecount 2")
	f.say(loginLines[:2]...)
	f.expect("hold release")
	f.say(loginLines[2:6]...)
	f.expect(`username "Auth" "bob"`, `password "Auth" "secret"`)
	if st := m.state(); st.connected || st.ended != nil || !st.alive.IsZero() {
		t.Errorf("before the connection: %+v", st)
	}
	f.say(slices.Concat(loginLines[6:], upLines, []string{connectedLine})...)
	eventually(t, "connected", func() bool { return m.state().connected })
	first := m.state().alive
	eventually(t, "alive again", func() bool { f.say(">BYTECOUNT:5000,6000"); return m.state().alive.After(first) })
	if err := m.stop(); err != nil {
		t.Fatal(err)
	}
	f.expect(commandStop)
	f.say("SUCCESS: signal SIGTERM thrown", ">STATE:1766577700,EXITING,SIGTERM,,,,,")
	f.conn.Close()
	m.wait(t)
	if st := m.state(); !errors.Is(st.ended, errClientEnded) || !st.connected || st.link.address.String() != "10.8.0.6" {
		t.Errorf("at the end: %+v", st)
	}
	if err := m.stop(); err == nil {
		t.Error("a stop of a client that left is not an error")
	}
}

func TestAClientThatIsRefusedIsStopped(t *testing.T) {
	m, f := startManagement(t, newTestSession(t), managementSilence)
	f.expect("state on", "bytecount 2")
	f.say(">PASSWORD:Verification Failed: 'Auth'")
	f.expect(commandStop)
	f.conn.Close()
	m.wait(t)
	if err := m.state().ended; !errors.Is(err, errServerRefusedLogin) {
		t.Errorf("the end of the socket replaced the cause: %v", err)
	}
}

func TestAHostileOrSilentClientEndsTheTunnel(t *testing.T) {
	for name, c := range map[string]struct {
		act  func(f *fakeClient)
		want string
	}{
		"silent":         {func(*fakeClient) {}, "it does not answer any more"},
		"half a line":    {func(f *fakeClient) { io.WriteString(f.conn, ">STATE:1,CONN") }, "it does not answer any more"},
		"very long line": {func(f *fakeClient) { io.WriteString(f.conn, strings.Repeat("x", maxManagementLine+1)) }, "a line far too long"},
		"gone":           {func(f *fakeClient) { f.conn.Close() }, ""},
	} {
		m, f := startManagement(t, newTestSession(t), 200*time.Millisecond)
		f.expect("state on", "bytecount 2")
		c.act(f)
		m.wait(t)
		want := errClientEnded.Error()
		if c.want != "" {
			want += ": " + c.want
		}
		if err := m.state().ended; err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", name, err, want)
		}
	}
}

func TestALineOfTheLongestSizeIsRead(t *testing.T) {
	m, f := startManagement(t, newTestSession(t), managementSilence)
	f.expect("state on", "bytecount 2")
	f.say(">LOG:"+strings.Repeat("x", maxManagementLine-7), ">HOLD:Waiting for hold release:0")
	f.expect("hold release")
	if err := m.state().ended; err != nil {
		t.Error(err)
	}
}

func FuzzOpenVPNLine(f *testing.F) {
	f.Add(strings.Join(connectedLines(), "\n"))
	f.Add(strings.Join(slices.Concat(upLines, upLines), "\n"))
	f.Add(">PASSWORD:Verification Failed: 'Auth' ['TEMP']\n>FATAL:x\n>UPDOWN:DOWN")
	f.Fuzz(func(t *testing.T, text string) {
		s := newTestSession(t)
		known := []string{commandHoldRelease, commandStop, `username "Auth" "bob"`, `password "Auth" "secret"`}
		for line := range strings.SplitSeq(text, "\n") {
			for _, command := range play(s, line) {
				if !slices.Contains(known, command) {
					t.Errorf("command %q", command)
				}
			}
		}
		if s.connected && (!isHost(s.link.address) || !isHost(s.link.dns) || s.link.mtu < minMTU || s.link.mtu > openVPNMTU || strings.HasPrefix(s.link.address.String(), "192.168.1.")) {
			t.Errorf("link %+v", s.link)
		}
		if s.ended != nil && len(s.ended.Error()) > 100 {
			t.Errorf("error %q", s.ended)
		}
	})
}
