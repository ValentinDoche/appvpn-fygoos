package appvpn

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// tunnelDialer opens App VPN's own sockets through the tunnel: they carry
// probeMark, which the routing sends there.
func tunnelDialer() *net.Dialer {
	return markedDialer("")
}

// portDialer is tunnelDialer for the secrets of the port forwarding: bound to the
// tunnel, its sockets fail when there is none, even without the kill switch.
func portDialer() *net.Dialer { return markedDialer(tunnelIf) }

func markedDialer(device string) *net.Dialer {
	return &net.Dialer{Timeout: 8 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, probeMark)
			if serr == nil && device != "" {
				serr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
			}
		}); err != nil {
			return err
		}
		return serr
	}}
}

// tunnelIP is the public IP of the tunnel, checked by App VPN itself.
func tunnelIP(ctx context.Context) string {
	ip, _ := publicIP(ctx, tunnelDialer())
	return ip
}

// tunnelResolver is the resolver seen when dns is asked through the tunnel:
// the answer an app must get.
func tunnelResolver(ctx context.Context, dns netip.Addr) netip.Addr {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return tunnelDialer().DialContext(ctx, network, netip.AddrPortFrom(dns, 53).String())
	}}
	return seenResolver(ctx, r.LookupTXT)
}

// probeAs runs "appvpn -probe" as the app's user, so its traffic follows the
// app's rules.
func probeAs(ctx context.Context, app App, askResolver bool) (ProbeResult, error) {
	var p ProbeResult
	self, err := os.Executable()
	if err != nil {
		return p, err
	}
	cmd := exec.CommandContext(ctx, self, "-probe")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if askResolver {
		cmd.Env = append(cmd.Env, resolverEnv+"=1")
	}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{
		Uid: uint32(app.UID), Gid: uint32(app.GID), Groups: []uint32{},
	}}
	out, err := cmd.Output()
	if err != nil {
		return p, fmt.Errorf("probe as %s: %w", app.User, err)
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return p, fmt.Errorf("probe as %s: %w", app.User, err)
	}
	return p, nil
}

// LeakTest compares what a selected app shows with the NAS's own IP and
// resolver.
func (m *Manager) LeakTest(ctx context.Context) {
	m.leakTest(ctx, m.probes)
}

func (m *Manager) leakTest(ctx context.Context, probes leakProbes) {
	if m.takeLeakSlot(ctx) {
		defer m.freeLeakSlot()
		m.runLeakTest(ctx, probes)
	}
}

// takeLeakSlot waits for the running test, if any. False: ctx ended first.
func (m *Manager) takeLeakSlot(ctx context.Context) bool {
	select {
	case m.leakSlot <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (m *Manager) freeLeakSlot() { <-m.leakSlot }

// runLeakTest is one test, with the slot taken.
func (m *Manager) runLeakTest(ctx context.Context, probes leakProbes) {
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	m.mu.Lock()
	cfg, status, cond := m.cfg, m.status, m.leakConditionsLocked()
	m.mu.Unlock()

	res := LeakResult{At: time.Now()}
	var app *App
	for _, a := range probes.apps(cfg) {
		if a.Missing {
			continue // its user cannot be checked now
		}
		if app == nil || (a.Running && !app.Running) {
			app = &a
		}
	}
	if app == nil {
		res.Error = "No app to test"
		m.setLeak(cond, res)
		return
	}
	res.App = app.Title
	if !cond.connected && !cond.killSwitch {
		// The apps use the home connection until the tunnel is routed: not a
		// leak, and nothing to ask as the app. Another test follows.
		res.Error = "You can test when the VPN is connected."
		m.setLeak(cond, res)
		return
	}

	// Not without the tunnel nor the kill switch, whatever runs above: the app's question would
	// itself go out through the home connection.
	askResolver := cond.connected || cond.killSwitch
	seen := leakAnswers{leakConditions: cond, vpnIP: parseAddr(status.PublicIP)}
	var wg sync.WaitGroup
	if dns := parseAddr(status.DNS); cond.connected && dns.IsValid() {
		seen.sharedDNS = cfg.asksFile() && isPublic(dns)
		wg.Go(func() { seen.expected = probes.expected(ctx, dns) })
	}
	home := probes.home(ctx, askResolver) // root: the NAS's normal route
	wg.Wait()
	seen.homeIP, seen.homeResolver = parseAddr(home.IP), parseAddr(home.Resolver)
	if !m.leakStillValid(cond) {
		return // the tunnel may be gone: do not ask as the app
	}
	p, err := probes.app(ctx, *app, askResolver)
	if caller.Err() != nil {
		return // the window was closed, or App VPN stops: this says nothing
	}
	if err != nil {
		res.Error = "The test could not run"
		m.setLeak(cond, res)
		return
	}
	res.IP, res.Country, res.DNS, res.IPv6 = p.IP, p.Country, p.DNS, p.IPv6
	res.judge(seen, parseAddr(p.Resolver))
	m.setLeak(cond, res)
}

func (m *Manager) leakConditionsLocked() leakConditions {
	return leakConditions{gen: m.gen, connected: m.status.State == StateConnected,
		killSwitch: m.cfg.KillSwitch, ipv6Blocked: m.cfg.ipv6Blocked()}
}

func (m *Manager) leakStillValid(c leakConditions) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return c == m.leakConditionsLocked()
}

// setLeak keeps the result, unless the connection or the options changed since
// the test started, or it passed while the rules failed: another test follows.
func (m *Manager) setLeak(c leakConditions, r LeakResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c != m.leakConditionsLocked() || r.NoLeak && m.rulesErr != nil {
		return
	}
	m.leak = &r
	if r.Error != "" {
		return
	}
	verdict := r.verdict()
	if c.connected { // otherwise it says nothing about a VPN
		m.lastLeak = &LastLeak{At: r.At, App: r.App, Verdict: verdict}
	}
	switch verdict {
	case verdictLeak:
		m.leaking = true
	case verdictNoLeak, verdictBlocked:
		m.leaking = false
	}
}
