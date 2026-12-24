package appvpn

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	diagnosticsLogLines = 200
	diagnosticsLogBytes = 256 << 10 // read from each log file, at most
)

// diagnostics is all that an export shows. The fields are chosen one by one:
// never put Config, View or a WireGuard dump here, they hold secrets.
type diagnostics struct {
	Version     string
	State       string
	Provider    string
	Protocol    string // WireGuard or OpenVPN, "" when signed out
	Server      string
	Attempt     int       // since the last success, 0 when connected
	RetryAt     time.Time // of the next connection, after an error
	Handshake   string    // age of the last one, "" when there is no tunnel
	KillSwitch  bool
	IPv6Blocked bool
	RulesFailed bool
	BootBlock   string   // the block of the start of the NAS: its file, and if it was found
	Port        string   // state of the port forwarding, "" when the provider has none
	QBittorrent string   // state of what is given to it
	Apps        []string // names of the selected apps
	Network     []commandResult
	Log         []string
}

// commandResult is what a command that shows our rules printed.
type commandResult struct{ command, output string }

// commandRunner is output, replaced in the tests.
type commandRunner func(stdin, name string, args ...string) (string, error)

// text returns the export, scrubbed as a whole, log and commands included.
func (d diagnostics) text(s *scrubber) string {
	var b strings.Builder
	fmt.Fprintf(&b, "App VPN %s, %s/%s\n\n", orNone(d.Version), runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "State: %s\nProvider: %s\nProtocol: %s\nServer: %s\n", d.State, orNone(d.Provider), orNone(d.Protocol), orNone(d.Server))
	if d.Attempt > 0 {
		fmt.Fprintf(&b, "Attempt: %d\n", d.Attempt)
	}
	if !d.RetryAt.IsZero() {
		fmt.Fprintf(&b, "Next attempt: %s\n", d.RetryAt.Format("2006/01/02 15:04:05")) // as in the log
	}
	fmt.Fprintf(&b, "Last handshake: %s\n", orNone(d.Handshake))
	fmt.Fprintf(&b, "Kill switch: %s\nIPv6 blocked: %s\nRules failed: %s\n", yesNo(d.KillSwitch), yesNo(d.IPv6Blocked), yesNo(d.RulesFailed))
	fmt.Fprintf(&b, "Block at boot: %s\n", orNone(d.BootBlock))
	if d.Port != "" {
		fmt.Fprintf(&b, "Port forwarding: %s\nPort in qBittorrent: %s\n", d.Port, d.QBittorrent)
	}
	fmt.Fprintf(&b, "Apps: %s\n", orNone(strings.Join(d.Apps, ", ")))
	for _, r := range d.Network {
		fmt.Fprintf(&b, "\n$ %s\n%s\n", r.command, orNone(strings.TrimSpace(r.output)))
	}
	fmt.Fprintf(&b, "\nLast %d log lines\n%s\n", len(d.Log), strings.Join(d.Log, "\n"))
	return s.scrub(b.String())
}

// ago is the age of a time read on the wall clock, "" for none.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	return max(now.Sub(t), 0).Round(time.Second).String() + " ago"
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// networkState shows our rules, routes and chains, and nothing of the other
// software. A command that fails shows its error.
func networkState(run commandRunner) []commandResult {
	var res []commandResult
	show := func(filter func(string) string, name string, args ...string) {
		out, err := run("", name, args...)
		if err != nil {
			out = "failed: " + err.Error()
		} else if filter != nil {
			out = filter(out)
		}
		res = append(res, commandResult{name + " " + strings.Join(args, " "), out})
	}
	show(ourRuleLines, "ip", ipv4, "rule", "show")
	show(ourRuleLines, "ip", ipv6, "rule", "show")
	show(nil, "ip", ipv4, "route", "show", "table", appsTable)
	show(nil, "ip", ipv4, "route", "show", "table", dnsTable)
	show(nil, "ip", ipv6, "route", "show", "table", blockTable6)
	for _, c := range chains {
		show(nil, c.cmd, "-t", c.table, "-S", c.name)
	}
	return res
}

// ourRuleLines keeps the lines of "ip rule show" that lead to our tables, even
// those parseRule does not know.
func ourRuleLines(out string) string {
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if i := slices.Index(f, "lookup"); i >= 0 && i+1 < len(f) && slices.Contains([]string{appsTable, dnsTable, blockTable6}, f[i+1]) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// lastLogLines returns the last n complete lines of the log, going back to the
// previous file after a rotation.
func lastLogLines(dir string, n int) ([]string, error) {
	var lines []string
	var errs []error
	for _, name := range []string{logFiles[1], logFiles[0]} {
		l, err := readLogLines(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
		lines = append(lines, l...)
	}
	return lines[max(0, len(lines)-n):], errors.Join(errs...)
}

// readLogLines leaves out an unfinished last line: half an address would not
// be recognised.
func readLogLines(path string) ([]string, error) {
	r, err := openLogEnd(path, diagnosticsLogBytes)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var lines []string
	for size := 0; size < 2*diagnosticsLogBytes; { // the log may grow meanwhile
		line, err := r.ReadString('\n')
		if err != nil {
			break // the end: an error here only shortens the log
		}
		size += len(line)
		lines = append(lines, strings.TrimRight(line, "\r\n"))
	}
	return lines, nil
}

// scrubber replaces what must not leave the NAS by placeholders. The same
// address always gets the same one, so the text can still be followed.
type scrubber struct {
	secrets []string         // of the current settings
	hosts   []*regexp.Regexp // servers of the user's files
	homeIP  netip.Addr
	public  map[netip.Addr]bool // of the VPN provider: kept
	labels  map[string]string   // address: placeholder
	count   map[string]int      // placeholders of each kind
}

var (
	// Any WireGuard key (32 bytes in base64), and any 64-digit hex string: a
	// NordVPN token. The NordLynx key is only known while there is a tunnel, and
	// the log may tell about an account that is signed out now: their form is
	// then all there is.
	keyPattern   = regexp.MustCompile(`[A-Za-z0-9+/]{43}=`)
	tokenPattern = regexp.MustCompile(`[0-9A-Fa-f]{64,}`)

	ipv4Pattern = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	// Also matches the time in the log, see ipv6Label.
	ipv6Pattern = regexp.MustCompile(`[0-9A-Fa-f:.]*:[0-9A-Fa-f.]*:[0-9A-Fa-f:.]*`)
	// The forwarded port in our rules, also one that is not ours any more.
	portPattern = regexp.MustCompile(`(--ctorigdstport|! --dport) \d+`)
	// 10:11:12, or the 01:00 of a time zone.
	timePattern = regexp.MustCompile(`^\d{1,2}:\d{2}(?::\d{2}(?:\.\d+)?)?$`)
	// "dial tcp 1.2.3.4:443: refused", left to ipv4Pattern.
	ipv4PortPattern = regexp.MustCompile(`^\d{1,3}(?:\.\d{1,3}){3}:\d+:$`)

	// Our log messages that name a server: "connected to H (IP:port)", "no
	// handshake from H for", those of a repair, and "endpoint H: error" (a
	// host, quoted with its port or not) of the versions up to 0.4.0.
	connectedPattern = regexp.MustCompile(`connected to (\S+) \((\S+)\)`)
	serverPatterns   = []*regexp.Regexp{
		regexp.MustCompile(`(?:connected to|no handshake from|no answer from|repaired, waiting for) (\S+)`),
		regexp.MustCompile(`tunnel: (\S+) answers again`),
		regexp.MustCompile(`endpoint "([^"]+)"`),
		regexp.MustCompile(`endpoint ([^\s":]+)(?::| must be)`),
	}
)

const nordDomain = ".nordvpn.com"

// newScrubber prepares the scrubbing of a text that ends with these log lines.
// tunnel is the one in place, empty when there is none; dns is its resolver and
// homeIP the NAS's public address, "" when not known.
func newScrubber(cfg Config, tunnel TunnelConfig, dns, homeIP string, logLines []string) *scrubber {
	s := &scrubber{public: map[netip.Addr]bool{}, labels: map[string]string{}, count: map[string]int{}}
	for _, secret := range cfg.secrets() {
		s.addSecret(secret)
	}
	s.addSecret(cfg.PortPayload)
	s.addSecret(cfg.PortSignature)
	s.addSecret(payloadToken(cfg.PortPayload))
	// With the address of the VPN, the port tells who the user is to other people.
	if port, _, err := claimedPort(cfg.PortPayload); err == nil {
		s.addSecret(strconv.Itoa(int(port)))
	}
	keep := func(text string, ok bool) {
		if a, err := netip.ParseAddr(text); err == nil {
			s.public[a.Unmap()] = ok
		}
	}
	keep(placeholderDNS, true) // in the rules even when the tunnel is down
	keep(dns, true)
	conf, endpoint, _ := parseWireGuard(cfg.Conf) // an error: what was read before it
	keep(conf.DNS.String(), true)
	// The servers last: the DNS of a file may be the address of its own server.
	s.addKeys(conf)
	keep(s.addHost(endpoint), false)
	for _, host := range remoteHosts(cfg.Conf) {
		keep(s.addHost(host), false)
	}
	s.addKeys(tunnel)
	if tunnel.Server != "" {
		nord := strings.HasSuffix(tunnel.Server, nordDomain)
		s.public[tunnel.Endpoint.Addr().Unmap()] = nord
		if !nord {
			s.addHost(tunnel.Server)
		}
	}
	for _, line := range logLines {
		if m := connectedPattern.FindStringSubmatch(line); m != nil {
			if ep, err := netip.ParseAddrPort(m[2]); err == nil {
				s.public[ep.Addr().Unmap()] = strings.HasSuffix(m[1], nordDomain)
			}
		}
		// The endpoint of a file used before the current settings.
		for _, re := range serverPatterns {
			if m := re.FindStringSubmatch(line); m != nil && !strings.HasSuffix(m[1], nordDomain) {
				s.addHost(m[1])
			}
		}
	}
	if a, err := netip.ParseAddr(homeIP); err == nil {
		s.homeIP = a.Unmap()
	}
	// The longest first: one may be a part of another, as a user name in its password.
	slices.SortStableFunc(s.secrets, func(a, b string) int { return len(b) - len(a) })
	return s
}

func (s *scrubber) addKeys(tc TunnelConfig) {
	for _, k := range [][]byte{tc.PrivateKey, tc.PresharedKey} {
		s.addSecret(strings.TrimRight(base64.StdEncoding.EncodeToString(k), "="))
	}
}

// literalPattern matches this text. A pattern must be valid UTF-8,
// the text of a file or of the log may not be: each wrong byte is replaced by
// U+FFFD, which matches any wrong byte.
func literalPattern(flags, text string) *regexp.Regexp {
	return regexp.MustCompile(flags + regexp.QuoteMeta(string([]rune(text))))
}

func (s *scrubber) addSecret(text string) {
	if text != "" {
		s.secrets = append(s.secrets, text)
	}
}

// addHost hides the host name of an endpoint (host or host:port) and returns
// the host. An address is left to the rules for addresses.
func (s *scrubber) addHost(endpoint string) string {
	host := endpoint
	if h, _, err := net.SplitHostPort(endpoint); err == nil {
		host = h
	}
	if _, err := netip.ParseAddr(host); err != nil && host != "" {
		s.hosts = append(s.hosts, literalPattern(`(?i)`, host))
	}
	return host
}

func (s *scrubber) scrub(text string) string {
	for _, secret := range s.secrets {
		text = strings.ReplaceAll(text, secret, "<secret>")
	}
	text = portPattern.ReplaceAllString(text, "$1 <secret>")
	text = keyPattern.ReplaceAllLiteralString(text, "<key>")
	text = tokenPattern.ReplaceAllLiteralString(text, "<secret>")
	for _, re := range s.hosts {
		text = re.ReplaceAllLiteralString(text, "<vpn-server>")
	}
	text = ipv6Pattern.ReplaceAllStringFunc(text, s.ipv6Label)
	return ipv4Pattern.ReplaceAllStringFunc(text, func(m string) string {
		a, err := netip.ParseAddr(m)
		if err != nil {
			return s.label("ip", m)
		}
		return s.addrLabel(a, m)
	})
}

// ipv6Label takes a run of hex digits, colons and dots: an address, maybe with
// the punctuation of the sentence, an IPv4 address and port, or a time. What is none of them is replaced
// too.
func (s *scrubber) ipv6Label(m string) string {
	if ipv4PortPattern.MatchString(m) {
		return m
	}
	for _, end := range []string{"", ":", "."} {
		core, ok := strings.CutSuffix(m, end)
		if !ok {
			continue
		}
		if a, err := netip.ParseAddr(core); err == nil {
			return s.addrLabel(a, core) + end
		}
		if timePattern.MatchString(core) {
			return m
		}
	}
	return s.label("ipv6", m)
}

// addrLabel returns the address as written when it may be shown.
func (s *scrubber) addrLabel(a netip.Addr, written string) string {
	a = a.Unmap()
	switch {
	case a == s.homeIP:
		return "<home-ip>"
	case s.public[a] || isLocalAddr(a):
		return written
	case a.Is4():
		return s.label("ip", a.String())
	}
	return s.label("ipv6", a.String())
}

func (s *scrubber) label(kind, value string) string {
	if s.labels[value] == "" {
		s.count[kind]++
		s.labels[value] = fmt.Sprintf("<%s-%d>", kind, s.count[kind])
	}
	return s.labels[value]
}

// sharedAddresses are used by providers behind their NAT, and by Tailscale.
var sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")

// isLocalAddr: the address says nothing about the home connection.
func isLocalAddr(a netip.Addr) bool {
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() ||
		sharedAddresses.Contains(a)
}
