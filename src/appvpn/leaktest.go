package appvpn

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"time"
)

const (
	probeTimeout = 40 * time.Second
	ipv6Target   = "api64.ipify.org:443"

	// resolverName is answered by Google with the address of the resolver that
	// asked. Final dot: no search domain.
	resolverName    = "o-o.myaddr.l.google.com."
	resolverTimeout = 5 * time.Second
	// resolverEnv=1 makes "appvpn -probe" look for the resolver too.
	resolverEnv = "APPVPN_PROBE_RESOLVER"
)

// ProbeResult is what the internet sees from one user.
type ProbeResult struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	DNS     bool   `json:"dns"`  // lookups work
	IPv6    bool   `json:"ipv6"` // IPv6 reaches the internet
	// Resolver that asked for this user, "" when not asked or not known.
	Resolver string `json:"resolver,omitempty"`
}

// LeakResult is the last leak test, run as one of the selected apps' users.
type LeakResult struct {
	At      time.Time `json:"at"`
	App     string    `json:"app"`
	IP      string    `json:"ip"`
	Country string    `json:"country,omitempty"`
	DNS     bool      `json:"dns"`
	IPv6    bool      `json:"ipv6"`
	HomeIP  bool      `json:"homeIP"` // the app shows the NAS's own IP
	NoLeak  bool      `json:"noLeak"`
	Blocked bool      `json:"blocked"` // the app could not get out at all
	// Resolver that asked for the app, once proven to be the tunnel's: another one
	// may be a home address, never shown here.
	Resolver string `json:"resolver"`
	DNSLeak  bool   `json:"dnsLeak"` // the app's DNS uses the home connection
	// Inconclusive: no leak seen, but an answer is missing or proves nothing.
	Inconclusive bool   `json:"inconclusive"`
	Cause        string `json:"cause,omitempty"` // of an inconclusive test, when there is one to act on
	Error        string `json:"error,omitempty"`
}

// LastLeak is the last verdict of a test made while connected, without any
// address. Its tunnel may be gone.
type LastLeak struct {
	At      time.Time `json:"at"`
	App     string    `json:"app"`
	Verdict string    `json:"verdict"`
}

// Verdicts of LastLeak.
const (
	verdictNoLeak       = "no_leak"
	verdictLeak         = "leak"
	verdictBlocked      = "blocked"
	verdictInconclusive = "inconclusive"
)

// verdict sums up a test that ran (no Error).
func (r LeakResult) verdict() string {
	switch {
	case r.Blocked:
		return verdictBlocked
	case r.NoLeak:
		return verdictNoLeak
	case r.Inconclusive:
		return verdictInconclusive
	}
	return verdictLeak
}

// Probe checks the public IPv4, DNS and IPv6 from the current user. The
// "appvpn -probe" command prints it, run as an app's user.
func Probe(ctx context.Context) ProbeResult {
	return probe(ctx, os.Getenv(resolverEnv) == "1")
}

func probe(ctx context.Context, askResolver bool) ProbeResult {
	var p ProbeResult
	var wg sync.WaitGroup
	if askResolver {
		wg.Go(func() {
			r := &net.Resolver{PreferGo: true}
			p.Resolver = addrString(seenResolver(ctx, r.LookupTXT))
		})
	}
	_, err := net.DefaultResolver.LookupHost(ctx, "api.nordvpn.com")
	p.DNS = err == nil
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	p.IP, p.Country = publicIP(ctx, dialer)
	if conn, err := dialer.DialContext(ctx, "tcp6", ipv6Target); err == nil {
		p.IPv6 = true
		conn.Close()
	}
	wg.Wait()
	return p
}

// seenResolver asks which resolver the internet sees behind lookup; invalid
// when there is no answer in time.
func seenResolver(ctx context.Context, lookup func(context.Context, string) ([]string, error)) netip.Addr {
	ctx, cancel := context.WithTimeout(ctx, resolverTimeout)
	defer cancel()
	records, err := lookup(ctx, resolverName)
	if err != nil {
		return netip.Addr{}
	}
	return resolverIn(records)
}

// resolverIn returns the first record that is an address. The others, such as
// "edns0-client-subnet 192.0.2.0/24", are not about the resolver.
func resolverIn(records []string) netip.Addr {
	for _, r := range records {
		if a := parseAddr(r); a.IsValid() {
			return a
		}
	}
	return netip.Addr{}
}

func addrString(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

// publicIPClient is for one request through dialer, over IPv4: it leaves no
// connection open.
func publicIPClient(dialer *net.Dialer) *http.Client {
	return &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", addr)
		},
	}}
}

// publicIP asks what IPv4 address the internet sees through dialer.
func publicIP(ctx context.Context, dialer *net.Dialer) (ip, country string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nordAPI+"/helpers/ips/insights", nil)
	if err != nil {
		return "", ""
	}
	resp, err := publicIPClient(dialer).Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	var ins struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
	}
	if json.NewDecoder(resp.Body).Decode(&ins) != nil {
		return "", ""
	}
	return ins.IP, ins.Country
}

// leakProbes are the measurements of a leak test, replaced in the tests.
type leakProbes struct {
	apps     func(Config) []App
	home     func(ctx context.Context, askResolver bool) ProbeResult
	app      func(ctx context.Context, app App, askResolver bool) (ProbeResult, error)
	expected func(ctx context.Context, dns netip.Addr) netip.Addr
}

// leakConditions are what a leak test depends on: once they change, its result
// is about something else.
type leakConditions struct {
	gen                                int // connection attempt
	connected, killSwitch, ipv6Blocked bool
}

// leakAnswers is what the app's answers are compared with. An address that is
// not known is invalid.
type leakAnswers struct {
	leakConditions
	homeIP       netip.Addr
	homeResolver netip.Addr // seen from the home connection
	expected     netip.Addr // seen by asking the tunnel's DNS directly
	vpnIP        netip.Addr
	// sharedDNS: the tunnel's DNS is one that the home connection may use too
	// (1.1.1.1 in a WireGuard file).
	sharedDNS bool
}

// judge sets the verdict from what the app shows and the resolver seen for it.
func (r *LeakResult) judge(seen leakAnswers, resolver netip.Addr) {
	ip := parseAddr(r.IP)
	r.HomeIP = ip.IsValid() && ip == seen.homeIP
	atHome := resolver.IsValid() && resolver == seen.homeIP
	nearHome := sameNetwork(resolver, seen.homeResolver)
	// Seen from both the tunnel and home (which may use the VPN provider's DNS
	// too), a resolver proves nothing: neither a leak nor its absence.
	expected := seen.expected.IsValid() && resolver.IsValid() &&
		(sameNetwork(resolver, seen.expected) || resolver == seen.vpnIP)
	r.DNSLeak = atHome || nearHome && !expected && !seen.sharedDNS
	homeKnown := seen.homeIP.IsValid() && seen.homeResolver.IsValid()
	proven := expected && homeKnown && !atHome && !nearHome
	if proven {
		r.Resolver = addrString(resolver)
	}
	byVPN := ip.IsValid() && (!seen.vpnIP.IsValid() || sameNetwork(ip, seen.vpnIP))
	cutOff := !seen.connected && seen.killSwitch && !ip.IsValid() && !r.DNS && !resolver.IsValid()
	switch {
	case r.HomeIP || r.DNSLeak || r.IPv6 && seen.ipv6Blocked: // leak
	case r.IPv6:
		r.Inconclusive, r.Cause = true, r.App+" can use your home IPv6 address, outside the VPN."
	case seen.homeIP.IsValid() && cutOff:
		r.Blocked = true // not a pass: there is no VPN to test
	case seen.homeIP.IsValid() && byVPN && proven:
		r.NoLeak = true
	default:
		r.Inconclusive = true
	}
}

// sameNetwork: addresses of the same /24, or /64 in IPv6. A resolver service
// answers from several neighbouring addresses.
func sameNetwork(a, b netip.Addr) bool {
	if !a.IsValid() || !b.IsValid() {
		return false
	}
	bits := 64
	if a.Is4() {
		bits = 24
	}
	return netip.PrefixFrom(a, bits).Contains(b) // false for the other family
}
