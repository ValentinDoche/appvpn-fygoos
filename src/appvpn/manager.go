//go:build linux

// Package appvpn sends the internet traffic of chosen FygoOS apps through a
// VPN: tunnel, per-app routing, kill switch, IPv6 block, leak test, and the
// HTTP API behind the App VPN window.
package appvpn

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Connection states shown in the UI.
const (
	StateDisconnected = "disconnected"
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateError        = "error"
)

// Options configure a Manager.
type Options struct {
	StateDir string // where config.json lives
	AppsDir  string // installed FygoOS apps, normally /var/apps
	AppName  string // our own appname, left out of the app list
}

// Status is the tunnel's state.
type Status struct {
	State string `json:"state"`
	// Reconnecting: connecting, after a tunnel of this account that worked.
	Reconnecting bool      `json:"reconnecting"`
	Error        string    `json:"error,omitempty"`
	Code         string    `json:"code,omitempty"`    // class of the error
	RetryAt      time.Time `json:"retryAt,omitzero"`  // next connection, in StateError
	Attempt      int       `json:"attempt,omitempty"` // connections tried since the last success, this one included
	Server       string    `json:"server,omitempty"`  // while connecting: the one tried now
	Country      string    `json:"country,omitempty"`
	City         string    `json:"city,omitempty"`
	DNS          string    `json:"dns,omitempty"`
	PublicIP     string    `json:"publicIP,omitempty"`
	Since        time.Time `json:"since,omitzero"`
	Handshake    time.Time `json:"handshake,omitzero"`
}

// LastTunnel is where the last tunnel that worked led to.
type LastTunnel struct {
	Server  string `json:"server,omitempty"` // not for a WireGuard file: its server is private
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
}

// Manager owns the config, the tunnel and the network rules.
type Manager struct {
	opts      Options
	version   string // of the package, "" when unknown
	providers map[string]Provider
	net       network
	publicIP  func(context.Context) string // of the tunnel, "" when unknown
	probes    leakProbes
	leakSlot  chan struct{} // held by the running leak test: one at a time
	retesting bool          // a leak test waits for the slot: no need for another

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	netMu  sync.Mutex // one tunnel change at a time

	mu       sync.Mutex
	cfg      Config
	lost     bool // the saved config is unreadable: the rules in place are not ours to remove
	status   Status
	tunnel   *liveTunnel // the tunnel in place, nil when there is none
	uids     []int       // the rules in place are for these users
	applied  bool        // the rules of the current config are in place
	rulesErr error       // the last change of the network rules failed: tick tries again
	missing  []string    // selected apps whose user is not known now
	leak     *LeakResult
	lastLeak *LastLeak   // the last verdict, kept once leak is cleared
	leaking  bool        // a leak was proven, and no test passed nor was the tunnel replaced since
	last     *LastTunnel // of this account
	speed    speedMeter
	checkErr error // the last check of the tunnel failed
	gen      int   // connection attempt, to drop stale results
	// cancelAttempt ends the attempt that is running, nil when there is none.
	// Until then the tunnel is in its hands.
	cancelAttempt context.CancelFunc
	attempts      int      // since the last success
	failed        []string // servers that failed since the last success: tried last
	backoff       backoff
	connectErr    string // last connection error logged
}

// New loads the saved config. When it cannot be read (ErrConfigUnreadable)
// the manager still works, signed out, and leaves the network rules as they
// are until the user signs in again. The users found in these rules then stay
// protected until their apps are selected again.
func New(opts Options) (*Manager, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	m := &Manager{
		opts:    opts,
		version: unquote(iniValue(filepath.Join(opts.AppsDir, opts.AppName, "manifest"), "", "version")),
		providers: map[string]Provider{
			ProviderNordVPN:   newNordVPN(client),
			ProviderWireGuard: wireGuardFile{resolver: net.DefaultResolver},
		},
		net:      kernel{},
		publicIP: tunnelIP,
		leakSlot: make(chan struct{}, 1),
		status:   Status{State: StateDisconnected},
	}
	m.probes = leakProbes{apps: m.selectedApps, home: probe, app: probeAs, expected: tunnelResolver}
	removeStaleTemps(opts.StateDir)
	cfg, err := loadConfig(opts.StateDir)
	m.cfg = cfg
	if err != nil {
		m.lost = true
		m.status.Error = "The saved settings could not be read. Sign in again, then select your apps again."
	}
	return m, err
}

// Start blocks the apps (kill switch) and connects if the user is signed in.
// The rules of the previous run are replaced, not removed first: the apps
// must not reach the internet in between.
func (m *Manager) Start(ctx context.Context) {
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.mu.Lock()
	signedIn := m.cfg.signedIn()
	switch {
	case signedIn:
		m.resolveAppsLocked()
		m.applyRulesLocked()
		m.tunnelDownLocked()
	case m.lost:
		log.Print("the network rules of the previous run, if any, stay in place")
	default:
		m.applyRulesLocked()
		m.tunnelDownLocked()
	}
	m.mu.Unlock()
	if signedIn {
		m.connect()
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.monitor(m.ctx)
	}()
}

// Stop waits for background work, then removes the tunnel. The rules stay
// when the kill switch is on: the apps are blocked until App VPN is back.
func (m *Manager) Stop() {
	m.cancel()
	m.wg.Wait()
	m.mu.Lock()
	cfg, lost := m.cfg, m.lost
	m.mu.Unlock()
	m.netMu.Lock()
	defer m.netMu.Unlock()
	if err := takeDown(m.net, cfg, lost); err != nil {
		log.Printf("stop: %v", err)
	}
}

// Down does what Stop does for a server that is not running any more (killed
// or crashed), from its saved config.
func Down(stateDir string) error {
	cfg, err := loadConfig(stateDir)
	return errors.Join(err, takeDown(kernel{}, cfg, err != nil))
}

// takeDown removes the tunnel. When the apps must stay blocked, the rules are
// applied first: the last apply may have failed, or the rules may be gone.
func takeDown(n network, cfg Config, lost bool) error {
	switch {
	case lost:
		n.tunnelDown()
		log.Print("tunnel removed; settings unreadable, the network rules stay in place")
		return nil
	case cfg.blocksWhenStopped():
		var err error
		if uids := cfg.uidList(); len(uids) > 0 { // none known: keep the rules in place
			err = n.apply(cfg.rules(netip.Addr{}))
		}
		n.tunnelDown()
		if err != nil {
			return fmt.Errorf("tunnel removed, but the apps may not be blocked: %w", err)
		}
		log.Print("tunnel removed; kill switch on, the selected apps stay blocked")
		return nil
	default:
		err := n.removeRules()
		n.tunnelDown()
		return err
	}
}

// rules returns the rules for the selected apps. dns is the provider's
// resolver, invalid when the tunnel is down.
func (c Config) rules(dns netip.Addr) firewallRules {
	return firewallRules{uids: c.uidList(), dns: dns, killSwitch: c.KillSwitch, blockIPv6: c.BlockIPv6}
}

// selectedApps returns the apps that use the VPN, in the config's order. An
// app that cannot be read is included with its last known UID, if any.
func (m *Manager) selectedApps(cfg Config) []App {
	running := runningUIDs()
	var res []App
	for _, name := range cfg.Apps {
		a, err := readApp(m.opts.AppsDir, name, running)
		if err != nil {
			a = missingApp(name, cfg.AppUIDs[name])
		}
		if a.UID != 0 && !a.Docker {
			res = append(res, a)
		}
	}
	return res
}

func missingApp(name string, uid int) App {
	return App{Name: name, Title: name, User: strconv.Itoa(uid), UID: uid, Missing: true}
}

// applyRulesLocked sets the routing and firewall rules for the selected apps,
// or removes them all when signed out; with mu held. The tunnel may be down:
// the kill switch then blocks. On failure tick tries again.
func (m *Manager) applyRulesLocked() error {
	if m.lost {
		return nil // the rules in place are not known
	}
	m.netMu.Lock()
	defer m.netMu.Unlock()
	var err error
	if m.cfg.signedIn() {
		m.uids = m.cfg.uidList()
		err = m.net.apply(m.cfg.rules(m.tunnelDNSLocked()))
	} else {
		m.uids = nil
		err = m.net.removeRules()
	}
	switch {
	case err != nil && (m.rulesErr == nil || m.rulesErr.Error() != err.Error()):
		log.Printf("network rules: %v", err)
	case err == nil && m.rulesErr != nil:
		log.Print("network rules: in place after a failure")
	}
	m.applied, m.rulesErr = err == nil && m.cfg.signedIn(), err
	return err
}

// tunnelDNSLocked is the resolver of the tunnel in place, whatever the state
// shown; with mu held. Invalid: tunnel down. A tunnel that waits for its
// handshake has no route: with the kill switch the DNS is blocked behind it,
// without it the apps still use the home connection, and their own resolver.
func (m *Manager) tunnelDNSLocked() netip.Addr {
	if m.tunnel == nil || !m.tunnel.routed && !m.cfg.KillSwitch {
		return netip.Addr{}
	}
	return m.tunnel.DNS
}

// tunnelDownLocked removes the tunnel; with mu held.
func (m *Manager) tunnelDownLocked() {
	m.tunnel = nil
	m.netMu.Lock()
	defer m.netMu.Unlock()
	m.net.tunnelDown()
}

// userMessage turns an error into a sentence for the UI.
func userMessage(err error) string {
	switch {
	case errors.Is(err, ErrBadCredentials):
		return "The provider refused your sign-in. Disconnect and sign in again."
	case errors.Is(err, ErrProviderDown):
		return "Cannot reach the provider."
	case errors.Is(err, ErrRateLimited):
		return "The provider asks to wait before the next connection."
	case errors.Is(err, ErrNoServer):
		return "No server available there. Pick another location."
	case errors.Is(err, errTunnelLost):
		return "The tunnel was lost."
	case errors.Is(err, errNoHandshake):
		return "The VPN server does not answer."
	case errors.Is(err, ErrInvalidWireGuard):
		return "The WireGuard file can't be used. Disconnect and choose another one."
	default:
		return "The tunnel could not start."
	}
}
