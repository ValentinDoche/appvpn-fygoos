package appvpn

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// serveKeys makes the fake PIA create the lab's WireGuard server with each key
// it receives. The resolver is PIA's, in a network that the apps reach by the
// home connection otherwise.
func (f *fakePIA) serveKeys(l lab, port uint16) {
	k := l.wireGuardKeys()
	sh := func(format string, args ...any) error {
		if out, err := exec.Command("sh", "-ec", fmt.Sprintf(format, args...)).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}
	accept := func(client string) error {
		public, err := decodeKey(client)
		if err != nil {
			return err
		}
		sh("nsenter -t %d -n ip link del %s", l.provider, wgServerIf) //nolint:errcheck // none the first time
		if err := wireGuardDevice(port, k.server, public); err != nil {
			return err
		}
		return sh("ip link set %[2]s netns %[1]d; nsenter -t %[1]d -n sh -ec 'ip link set lo up; ip link set %[2]s up; "+
			"ip addr add %[3]s/32 dev %[2]s; ip addr add 1.1.1.1/32 dev %[2]s; ip route add %[4]s dev %[2]s'", l.provider, wgServerIf, piaDNS, tunnelIP4)
	}
	f.addKey = func(q piaRequest) (int, string) { // not in the test's goroutine: no Fatal here
		if err := accept(q.key); err != nil {
			f.problems = append(f.problems, err.Error())
			return 500, ""
		}
		return 200, fmt.Sprintf(`{"status":"OK","server_key":"%s","server_port":%d,"peer_ip":"%s","dns_servers":["%s"]}`,
			base64.StdEncoding.EncodeToString(k.serverPub), port, tunnelIP4, piaDNS)
	}
}

func TestNetnsPIAConnectsWithAKeyOfItsOwnAndRegistersAnotherOneWhenTheTunnelIsLost(t *testing.T) {
	l := newLab(t)
	f, p := newFakePIA(t)
	p.networks = newPIA().networks
	f.regions = []map[string]any{piaPlace("France", "FR", false, "paris1")}
	f.serveKeys(l, 51995)
	cfg := oneApp()
	cfg.Provider, cfg.Token = ProviderPIA, ""
	cfg.Username, cfg.Password = piaUser.Username, piaUser.Password
	m, _ := fakeManager(t, cfg)
	m.net = newKernel()
	locked(m, func() { m.providers[ProviderPIA] = p })
	expect := func(when, web string) {
		t.Helper()
		l.expect(when, appUID, "tcp4", "1.1.1.1:80", web)
		l.expect(when, appUID, "udp4", "192.168.1.1:53", web)
		l.expect(when, appUID, "udp4", piaDNS+":53", web)
	}
	keys := func(when string, want int) {
		t.Helper()
		if got := len(f.servers()); got != want {
			t.Errorf("%s: %d keys registered, want %d", when, got, want)
		}
	}
	connect := func(when string) {
		t.Helper()
		m.connect()
		m.wg.Wait()
		expectState(t, when, m, StateConnected)
		expect(when, "tunnel")
	}
	m.mu.Lock()
	err := m.applyRulesLocked()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	w := l.watchLeaks()
	w.expectNone("connection", w.during(func() { connect("connected") }))
	keys("connected", 1)
	if v := m.View(); v.Status.Country != "France" || v.Status.DNS != piaDNS || v.Status.Server != "paris1" {
		t.Errorf("status %+v", v.Status)
	}

	w.expectNone("interface lost", w.during(func() {
		l.sh("ip link del appvpn0")
		expect("interface lost", "blocked")
		if !m.tick(time.Now().Add(stableAfter), false) {
			t.Error("the lost interface is not replaced")
		}
		connect("after the loss")
	}))
	keys("after the loss", 2)

	// A server that knows the key no more: repaired with the same one in vain,
	// then a new one.
	w.expectNone("key forgotten", w.during(func() {
		l.sh(fmt.Sprintf("nsenter -t %d -n ip link del %s; ip link set appvpn0 down", l.provider, wgServerIf))
		if m.tick(time.Now(), true) {
			t.Error("replaced instead of repaired")
		}
		keys("repair", 2)
		expect("no answer", "blocked")
		if !m.tick(time.Now().Add(stableAfter), true) {
			t.Error("the silent tunnel is not replaced")
		}
		connect("after a silent server")
	}))
	keys("after a silent server", 3)
	w.stop()

	var refused atomic.Int32
	f.change(func() {
		f.addKey = func(piaRequest) (int, string) { refused.Add(1); return 200, piaLoginFailed }
	})
	if err := m.Reconnect(context.Background()); !errors.Is(err, ErrTunnelKept) || !errors.Is(err, errKeyRefused) {
		t.Errorf("refused key: err = %v", err)
	}
	expectState(t, "refused key", m, StateConnected)
	expect("refused key", "tunnel")
	if refused.Load() != 2 {
		t.Errorf("asked %d times, want 2: with the kept token, then with a new one", refused.Load())
	}
	if text := m.Diagnostics(output); strings.Contains(text, "canary") || strings.Contains(text, piaUser.Username) || strings.Contains(text, "paris1") {
		t.Errorf("a secret in the diagnostics:\n%s", text)
	}
	m.Stop()
	expect("stopped", "blocked")
}

func TestNetnsPIATakesNoAddressNorDNSOfTheHomeNetwork(t *testing.T) {
	l := newLab(t)
	l.sh("ip addr add 10.0.0.242/32 dev home0")
	f, p := newFakePIA(t)
	p.networks = newPIA().networks
	f.regions = []map[string]any{piaPlace("France", "FR", false, "paris1")}
	f.serveKeys(l, 51996)
	accept, address := f.addKey, "192.168.1.1" // the home router's
	f.addKey = func(q piaRequest) (int, string) {
		code, body := accept(q)
		body = strings.Replace(body, tunnelIP4, address, 1)
		return code, strings.Replace(body, `["`+piaDNS, `["192.168.1.2","10.0.0.242","`+tunnelIP4+`","`+piaDNS, 1) // three times the NAS
	}
	cfg := oneApp()
	cfg.Provider, cfg.Token = ProviderPIA, ""
	cfg.Username, cfg.Password = piaUser.Username, piaUser.Password
	m, _ := fakeManager(t, cfg)
	m.net = newKernel()
	locked(m, func() { m.providers[ProviderPIA] = p })
	m.connect()
	m.wg.Wait()
	expectState(t, "an address of the home network", m, StateError)
	l.expect("an address of the home network", appUID, "tcp4", "192.168.1.1:80", "home")
	l.expect("an address of the home network", appUID, "tcp4", "1.1.1.1:80", "blocked")

	f.change(func() { address = tunnelIP4 })
	m.connect()
	m.wg.Wait()
	expectState(t, "connected", m, StateConnected)
	if dns := m.View().Status.DNS; dns != piaDNS {
		t.Errorf("DNS %s", dns)
	}
	l.expect("DNS", appUID, "udp4", "192.168.1.1:53", "tunnel")
	l.expect("web", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	l.expect("home", appUID, "tcp4", "192.168.1.1:80", "home")
	l.expect("another user", otherUID, "tcp4", "192.168.1.1:80", "home")
	m.Stop()
	l.expect("stopped", appUID, "udp4", "192.168.1.1:53", "blocked")
}
