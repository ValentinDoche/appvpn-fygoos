package appvpn

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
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
	m.leaks.test(ctx, m.leaks.probes)
}

// leakSettingLocked is what a leak test needs to know; with mu held.
func (m *Manager) leakSettingLocked() leakSetting {
	return leakSetting{
		leakConditions: leakConditions{gen: m.gen, connected: m.status.State == StateConnected,
			killSwitch: m.cfg.KillSwitch, ipv6Blocked: m.cfg.ipv6Blocked()},
		cfg: m.cfg, status: m.status, rulesFailed: m.rulesErr != nil,
	}
}

// retestLocked runs the leak test again in the background; with mu held.
func (m *Manager) retestLocked() {
	if m.ctx != nil { // nil: not started (tests)
		m.leaks.retestLocked(m.ctx, m.wg.Go)
	}
}
