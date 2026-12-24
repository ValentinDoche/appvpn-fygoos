package appvpn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The network tests of OpenVPN: the client of the package on both sides, next to
// this test binary. The server listens in the home network's namespace, and its
// clients come out in the provider's, as for WireGuard.

const ovpnServerIf = "ovpnserver"

var ovpnLogin = Credentials{Username: "bob", Password: `p\"a' s#;ä€`}

type openVPNServer struct {
	lab
	dir, program string
	proto        string
	extra        string // added to its configuration
	keys         string // its certificates
	ca           string
	cmd          *exec.Cmd
}

// openVPNAtHome starts a server on vpnServer.
func (l lab) openVPNAtHome(proto, extra string) *openVPNServer {
	l.t.Helper()
	s := &openVPNServer{lab: l, dir: l.t.TempDir(), program: newOpenVPNRunner().program, proto: proto, extra: extra}
	if _, err := os.Stat(s.program); err != nil {
		l.t.Fatalf("the OpenVPN client must be next to the tests: %v", err)
	}
	s.keys, s.ca = serverCertificate(l.t)
	for name, text := range map[string]string{
		"want":    ovpnLogin.Username + "\n" + ovpnLogin.Password + "\n",
		"check":   "#!/bin/sh\ncmp -s \"$1\" " + s.dir + "/want\n",
		"DEFAULT": "ifconfig-push " + tunnelIP4 + " 255.255.255.0\n",
	} {
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(text), 0o755); err != nil {
			l.t.Fatal(err)
		}
	}
	l.t.Cleanup(func() {
		s.kill()
		if l.t.Failed() {
			log, _ := os.ReadFile(filepath.Join(s.dir, "log"))
			l.t.Logf("log of the server:\n%s", log)
		}
	})
	s.start()
	return s
}

func serverCertificate(t *testing.T) (keys, ca string) {
	t.Helper()
	pair := func() (ed25519.PublicKey, ed25519.PrivateKey) {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return public, private
	}
	caPublic, caPrivate := pair()
	public, private := pair()
	authority := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	server := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "server"}, NotBefore: authority.NotBefore,
		NotAfter: authority.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	caDER, err := x509.CreateCertificate(rand.Reader, authority, authority, caPublic, caPrivate)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, server, authority, public, caPrivate)
	if err != nil {
		t.Fatal(err)
	}
	ca = pemText("CERTIFICATE", caDER)
	return inline("ca", ca) + inline("cert", pemText("CERTIFICATE", der)) + inline("key", pkcs8(private)), ca
}

func (s *openVPNServer) start() {
	s.t.Helper()
	log, err := os.OpenFile(filepath.Join(s.dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	defer log.Close()
	proto := "udp4"
	if s.proto == protoTCP {
		proto = "tcp4-server"
	}
	s.cmd = exec.Command("nsenter", "-t", strconv.Itoa(s.home), "-n", s.program, "--config", "stdin")
	s.cmd.Stdin = strings.NewReader("mode server\ntls-server\ndev " + ovpnServerIf + "\ndev-type tun\ndisable-dco\ntopology subnet\nifconfig 10.5.0.1 255.255.255.0\n" +
		"ifconfig-noexec\nroute-noexec\nclient-config-dir " + s.dir + "\nproto " + proto + "\nlocal " + vpnServer + "\nport 1194\ndh none\nverify-client-cert none\n" +
		"username-as-common-name\nscript-security 2\nauth-user-pass-verify " + s.dir + "/check via-file\ntmp-dir " + s.dir + "\nkeepalive 1 5\nverb 3\n" +
		"push \"topology subnet\"\npush \"redirect-gateway def1\"\npush \"dhcp-option DNS 10.2.0.1\"\n" + s.extra + s.keys)
	s.cmd.Stdout, s.cmd.Stderr = log, log
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := s.cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	within(s.t, "the server's interface", 5*time.Second, func() bool {
		return exec.Command("nsenter", "-t", strconv.Itoa(s.home), "-n", "ip", "link", "set", ovpnServerIf, "netns", strconv.Itoa(s.provider)).Run() == nil
	})
	s.sh(fmt.Sprintf("nsenter -t %[1]d -n sh -ec 'ip link set lo up; ip link set %[2]s mtu 1400 up; ip addr add 10.2.0.1/32 dev %[2]s; ip addr add 1.1.1.1/32 dev %[2]s; ip route add %[3]s dev %[2]s'",
		s.provider, ovpnServerIf, tunnelIP4))
}

func (s *openVPNServer) kill() {
	if s.cmd != nil {
		s.cmd.Process.Kill()
		s.cmd.Wait()
		s.cmd = nil
	}
}

// file is what a user gets from the provider.
func (s *openVPNServer) file() string {
	return "client\ndev tun\nproto " + s.proto + "\nremote " + vpnServer + " 1194\nauth-user-pass\nremote-cert-tls server\n" + inline("ca", s.ca)
}

// config is that of a user who chose the file.
func (s *openVPNServer) config() Config {
	cfg := oneApp() // appUID
	cfg.Provider, cfg.Credentials = ProviderOpenVPN, ovpnLogin
	cfg.Conf = s.file()
	return cfg
}

func (l lab) openVPNFileAtHome() Config { return l.openVPNAtHome(protoUDP, "").config() }

// openVPNClients are the clients that run, whoever started them.
func openVPNClients(t *testing.T) []int {
	t.Helper()
	paths, err := filepath.Glob("/proc/[0-9]*")
	if err != nil {
		t.Fatal(err)
	}
	var res []int
	for _, path := range paths {
		if newOpenVPNRunner().isClient(path) {
			pid, _ := strconv.Atoi(filepath.Base(path))
			res = append(res, pid)
		}
	}
	return res
}

func expectNoOpenVPN(t *testing.T, when string) {
	t.Helper()
	within(t, when+": no client left", 3*time.Second, func() bool { return len(openVPNClients(t)) == 0 })
	if left, _ := filepath.Glob("/run/" + openVPNRunName + "*"); len(left) > 0 {
		t.Errorf("%s: left %v", when, left)
	}
}

// openVPNManager is a manager with the real network and the real provider, but
// for its monitor: the test asks for each check.
func openVPNManager(t *testing.T, cfg Config) *Manager {
	t.Helper()
	m, _ := fakeManager(t, cfg)
	m.net = newKernel()
	m.providers[ProviderOpenVPN] = openVPNFile{}
	return m
}

func connectNow(t *testing.T, when string, m *Manager) {
	t.Helper()
	m.connect()
	m.wg.Wait()
	expectState(t, when, m, StateConnected)
}

// lostWithin ticks until the manager gives up the tunnel: it reconnects at once
// when it lasted, later when it is new, as here.
func lostWithin(t *testing.T, when string, m *Manager, limit time.Duration) time.Duration {
	t.Helper()
	begin := time.Now()
	within(t, when+": the loss is seen", limit, func() bool { return m.tick(time.Now(), true) || m.View().Status.State == StateError })
	return time.Since(begin)
}

func TestNetnsTheOpenVPNClientRunsWithoutAnyRight(t *testing.T) {
	l := newLab(t)
	s := l.openVPNAtHome(protoUDP, "")
	m := openVPNManager(t, s.config())
	connectNow(t, "connect", m)
	l.expect("connected", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	l.expect("connected", appUID, "udp4", "192.168.1.1:53", "tunnel")
	l.expect("connected", otherUID, "tcp4", "1.1.1.1:80", "home")
	if v := m.View(); v.Status.DNS != "10.2.0.1" || v.Status.Protocol != "OpenVPN" || v.Status.Handshake.IsZero() {
		t.Errorf("status %+v", v.Status)
	}

	clients := openVPNClients(t)
	if len(clients) != 1 {
		t.Fatalf("clients: %v", clients)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", clients[0]))
	if err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(openVPNUser)
	want := map[string]string{"Uid": strings.Repeat(id+" ", 4), "Gid": strings.Repeat(id+" ", 4), "Groups": "",
		"CapInh": "0000000000000000", "CapPrm": "0000000000000000", "CapEff": "0000000000000000", "CapAmb": "0000000000000000"}
	for _, line := range strings.Split(string(data), "\n") {
		name, value, _ := strings.Cut(line, ":")
		if w, ok := want[name]; ok {
			delete(want, name)
			if got := strings.Join(strings.Fields(value), " "); got != strings.TrimSpace(w) {
				t.Errorf("%s: %q, want %q", name, got, w)
			}
		}
	}
	if len(want) > 0 {
		t.Errorf("not in the status: %v", want)
	}
	for what, secret := range map[string]string{"environ": "", "cmdline": openVPNProgram + "\x00--config\x00stdin\x00"} {
		if got, err := os.ReadFile(fmt.Sprintf("/proc/%d/%s", clients[0], what)); err != nil || string(got) != secret {
			t.Errorf("%s: %q, %v", what, got, err)
		}
	}
	if left, _ := filepath.Glob("/run/" + openVPNRunName + "*"); len(left) > 0 {
		t.Errorf("the folder of the socket stays: %v", left)
	}
	if out := l.sh("ip -d addr show dev appvpn0"); !strings.Contains(out, "inet "+tunnelIP4+"/32") || !strings.Contains(out, "mtu 1400") ||
		!strings.Contains(out, "persist on") || !strings.Contains(out, "user "+id) || strings.Contains(out, "inet6") {
		t.Errorf("interface: %s", out)
	}
	// The interface is only for that user.
	other := exec.Command(newOpenVPNRunner().program, "--dev", tunnelIf, "--dev-type", "tun", "--ifconfig-noexec", "--remote", "127.0.0.1")
	other.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Credential: &syscall.Credential{Uid: otherUID, Gid: otherUID}}
	if out, err := other.CombinedOutput(); err == nil || !strings.Contains(string(out), "TUNSETIFF") {
		t.Errorf("another user opens the interface: %v, %s", err, out)
	}
	m.Stop()
	expectNoOpenVPN(t, "stopped")
	l.expect("stopped", appUID, "tcp4", "1.1.1.1:80", "blocked")
}

func TestNetnsNoPacketLeavesWhateverHappensToAnOpenVPNTunnel(t *testing.T) {
	l := newLab(t)
	s := l.openVPNAtHome(protoUDP, "")
	m := openVPNManager(t, s.config())
	m.mu.Lock()
	err := m.applyRulesLocked()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	w := l.watchLeaks()
	step := func(when string, do func()) { t.Helper(); w.expectNone(when, w.during(do)) }
	reached := func(when string) {
		t.Helper()
		l.expect(when, appUID, "tcp4", "1.1.1.1:80", "tunnel")
		l.expect(when, appUID, "udp4", "192.168.1.1:53", "tunnel")
	}
	blocked := func(when string) { t.Helper(); l.expect(when, appUID, "tcp4", "1.1.1.1:80", "blocked") }

	step("connect", func() { connectNow(t, "connect", m); reached("connect") })
	step("idle", func() {
		// The tunnel is in use: longer than what the server gives it to answer.
		for range 7 {
			time.Sleep(time.Second)
			if m.tick(time.Now(), true) {
				t.Fatal("a good tunnel is lost")
			}
		}
		reached("idle")
	})
	step("interface down, then repaired", func() {
		l.sh("ip link set appvpn0 down")
		m.tick(time.Now(), true)
		time.Sleep(300 * time.Millisecond)
		m.tick(time.Now(), true)
		reached("repaired")
	})
	step("client killed", func() {
		for _, pid := range openVPNClients(t) {
			syscall.Kill(pid, syscall.SIGKILL)
		}
		lostWithin(t, "client killed", m, 2*time.Second)
		blocked("client killed")
		connectNow(t, "client killed", m)
		reached("client killed, reconnected")
	})
	step("interface deleted", func() {
		l.sh("ip link del appvpn0")
		lostWithin(t, "interface deleted", m, 3*time.Second)
		connectNow(t, "interface deleted", m)
		reached("interface deleted, reconnected")
	})
	step("server silent", func() {
		s.cmd.Process.Signal(syscall.SIGSTOP)
		t.Logf("seen after %s", lostWithin(t, "server silent", m, managementSilence+5*time.Second))
		blocked("server silent")
		s.cmd.Process.Signal(syscall.SIGCONT)
	})
	step("server gone", func() {
		s.kill()
		m.connect()
		m.wg.Wait()
		expectState(t, "server gone", m, StateError)
		if st := m.View().Status; st.Code != codeNoHandshake {
			t.Errorf("server gone: %+v", st)
		}
		blocked("server gone")
		expectNoOpenVPN(t, "server gone")
	})
	step("server back", func() { s.start(); connectNow(t, "server back", m); reached("server back") })
	step("five reconnections", func() {
		for range 5 {
			if err := m.Reconnect(); err != nil {
				t.Fatal(err)
			}
			m.wg.Wait()
			expectState(t, "reconnection", m, StateConnected)
			if n := len(openVPNClients(t)); n != 1 {
				t.Errorf("%d clients", n)
			}
		}
		reached("five reconnections")
	})
	step("wrong password", func() {
		wrong := s.config().Credentials
		wrong.Password = "canary"
		if err := m.SignIn(context.Background(), ProviderOpenVPN, wrong); err != nil {
			t.Fatal(err)
		}
		m.wg.Wait()
		if st := m.View().Status; st.State != StateError || st.Code != codeBadCredentials || st.RetryAt.IsZero() {
			t.Errorf("wrong password: %+v", st)
		}
		blocked("wrong password")
		expectNoOpenVPN(t, "wrong password")
	})
	step("right password", func() {
		if err := m.SignIn(context.Background(), ProviderOpenVPN, ovpnLogin); err != nil { // the file is kept
			t.Fatal(err)
		}
		m.wg.Wait()
		expectState(t, "right password", m, StateConnected)
		reached("right password")
	})
	step("stop", m.Stop)
	expectNoOpenVPN(t, "stop")
	w.stop()
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	l.expect("signed out", appUID, "tcp4", "1.1.1.1:80", "home")
}

func TestNetnsASignOutEndsTheOpenVPNClientAndOpensTheApp(t *testing.T) {
	l := newLab(t)
	m := openVPNManager(t, l.openVPNAtHome(protoTCP, "").config())
	connectNow(t, "over TCP", m)
	l.expect("over TCP", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	if err := m.SignOut(); err != nil {
		t.Fatal(err)
	}
	expectNoOpenVPN(t, "signed out")
	if tunnelIndex() != 0 {
		t.Error("the interface is still there")
	}
	l.expect("signed out", appUID, "tcp4", "1.1.1.1:80", "home")
}

func TestNetnsOpenVPNWithoutTheKillSwitchOnlyOpensTheAppWithoutATunnel(t *testing.T) {
	l := newLab(t)
	cfg := l.openVPNAtHome(protoUDP, "").config()
	cfg.KillSwitch = false
	m := openVPNManager(t, cfg)
	connectNow(t, "connect", m)
	l.expect("connected", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	l.expect("connected", appUID, "udp4", "192.168.1.1:53", "tunnel")
	m.Stop()
	l.expect("stopped", appUID, "tcp4", "1.1.1.1:80", "home")
}

func TestNetnsWhatAnOpenVPNServerPushesChangesNothingOnTheNAS(t *testing.T) {
	for name, c := range map[string]struct {
		extra string
		want  error
	}{
		"routes and DNS": {"push \"route 9.9.9.0 255.255.255.0\"\npush \"block-ipv6\"\npush \"dhcp-option DNS 192.168.1.1\"\npush \"ifconfig-ipv6 fd00::2/64 fd00::1\"\npush \"route-ipv6 ::/0\"\n", nil},
		"compression":    {"push \"compress lz4\"\n", errServerCompresses},
		// The address is one of the home network: the NAS would lose it.
		"home address": {"client-config-dir HOME\n", errOwnNetwork},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLab(t)
			home := t.TempDir()
			if err := os.WriteFile(filepath.Join(home, "DEFAULT"), []byte("ifconfig-push 192.168.1.77 255.255.255.0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			m := openVPNManager(t, l.openVPNAtHome(protoUDP, strings.Replace(c.extra, "HOME", home, 1)).config())
			const show = "ip -4 route; ip -6 route; ip -o addr show dev home0; ip rule show priority 32766"
			before := l.sh(show)
			m.connect()
			m.wg.Wait()
			if after := l.sh(show); after != before {
				t.Errorf("the network of the NAS changed:\n%s\nbefore:\n%s", after, before)
			}
			if c.want == nil {
				expectState(t, name, m, StateConnected)
				l.expect(name, appUID, "udp4", "1.1.1.1:53", "tunnel")
			} else if st := m.View().Status; st.State != StateError || st.Error != userMessage(c.want, m.config()) {
				t.Errorf("status %+v", st)
			}
			m.Stop()
			expectNoOpenVPN(t, "stopped")
		})
	}
}

func TestNetnsAnOldOpenVPNClientIsStoppedAtTheStart(t *testing.T) {
	newLab(t)
	r := newOpenVPNRunner()
	if err := r.addTun(); err != nil {
		t.Fatal(err)
	}
	conf := mustParseOpenVPN(t, plainOVPN).render(netip.MustParseAddrPort(vpnServer+":1194"), protoUDP)
	old, err := r.start(openVPNParams{config: conf, username: "bob", password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	// Left by a program killed while the client was starting.
	if err := os.Mkdir(filepath.Join(r.runDir, openVPNRunName+"test"), 0o700); err != nil {
		t.Fatal(err)
	}
	if n := len(openVPNClients(t)); n != 1 {
		t.Fatalf("%d clients", n)
	}
	if err := Cleanup(); err != nil {
		t.Error(err)
	}
	within(t, "the old client", time.Second, isDone(old.done))
	expectNoOpenVPN(t, "cleanup")
}

func TestNetnsNoPacketOfTheAppLeavesDuringTheLifeOfTheRealProgramWithOpenVPN(t *testing.T) {
	lifecycle(t, os.Getenv("PATH"), lab.openVPNFileAtHome, func(w leakWatch, p phase, k leaks) {
		w.t.Helper()
		w.expectNone(p.name, k)
		if slices.Contains([]string{"stop", "kill -9, nothing after it", "kill -9, then -down", "kill -9 during a reconnection, then -down"}, p.name) || strings.Contains(p.name, "12 moments") {
			expectNoOpenVPN(w.t, p.name)
		}
		if p.name == "connected" {
			if n := len(openVPNClients(w.t)); n != 1 {
				w.t.Errorf("connected with %d clients", n)
			}
		}
	})
}
