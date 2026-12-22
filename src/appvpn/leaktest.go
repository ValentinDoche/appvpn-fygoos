//go:build linux

package appvpn

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const (
	probeTimeout = 40 * time.Second
	ipv6Target   = "api64.ipify.org:443"
)

// ProbeResult is what the internet sees from one user.
type ProbeResult struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	DNS     bool   `json:"dns"`  // lookups work
	IPv6    bool   `json:"ipv6"` // IPv6 reaches the internet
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
	// Inconclusive: no leak seen, but an address needed to compare is missing.
	Inconclusive bool   `json:"inconclusive"`
	Error        string `json:"error,omitempty"`
}

// Probe checks the public IPv4, DNS and IPv6 from the current user. The
// "appvpn -probe" command prints it, run as an app's user.
func Probe(ctx context.Context) ProbeResult {
	var p ProbeResult
	_, err := net.DefaultResolver.LookupHost(ctx, "api.nordvpn.com")
	p.DNS = err == nil
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	p.IP, p.Country = publicIP(ctx, dialer)
	if conn, err := dialer.DialContext(ctx, "tcp6", ipv6Target); err == nil {
		p.IPv6 = true
		conn.Close()
	}
	return p
}

// publicIP asks what IPv4 address the internet sees through dialer.
func publicIP(ctx context.Context, dialer *net.Dialer) (ip, country string) {
	client := &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", addr)
		},
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nordAPI+"/helpers/ips/insights", nil)
	if err != nil {
		return "", ""
	}
	resp, err := client.Do(req)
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

// tunnelIP is the public IP of the tunnel, checked by App VPN itself: its
// sockets carry probeMark, which the routing sends through the tunnel.
func tunnelIP(ctx context.Context) string {
	dialer := &net.Dialer{Timeout: 8 * time.Second, Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, probeMark)
		}); err != nil {
			return err
		}
		return serr
	}}
	ip, _ := publicIP(ctx, dialer)
	return ip
}

// probeAs runs "appvpn -probe" as the app's user, so its traffic follows the
// app's rules.
func probeAs(ctx context.Context, app App) (ProbeResult, error) {
	var p ProbeResult
	self, err := os.Executable()
	if err != nil {
		return p, err
	}
	cmd := exec.CommandContext(ctx, self, "-probe")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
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

// LeakTest compares what a selected app shows with the NAS's own IP.
func (m *Manager) LeakTest(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	m.mu.Lock()
	cfg, connected := m.cfg, m.status.State == StateConnected
	m.mu.Unlock()

	res := LeakResult{At: time.Now()}
	var app *App
	for _, a := range m.selectedApps(cfg) {
		if a.Missing {
			continue // its user cannot be checked now
		}
		if app == nil || (a.Running && !app.Running) {
			a := a
			app = &a
		}
	}
	if app == nil {
		res.Error = "No app uses the VPN."
		m.setLeak(res)
		return
	}
	res.App = app.Title
	home := Probe(ctx) // root: the NAS's normal route
	p, err := probeAs(ctx, *app)
	if err != nil {
		res.Error = "The test could not run."
		m.setLeak(res)
		return
	}
	res.IP, res.Country, res.DNS, res.IPv6 = p.IP, p.Country, p.DNS, p.IPv6
	res.judge(home.IP, cfg.ipv6Blocked(), connected)
	m.setLeak(res)
}

// judge sets the verdict from what the app shows and the NAS's own IP ("" when
// unknown).
func (r *LeakResult) judge(homeIP string, ipv6Blocked, connected bool) {
	r.HomeIP = r.IP != "" && r.IP == homeIP
	switch {
	case r.HomeIP || r.IPv6 && ipv6Blocked: // leak
	case homeIP == "" || r.IP == "" && connected:
		r.Inconclusive = true
	default:
		r.NoLeak = true
	}
}

func (m *Manager) setLeak(r LeakResult) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leak = &r
}
