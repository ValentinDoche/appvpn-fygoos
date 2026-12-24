package appvpn

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// daemon runs the real program, built next to this test binary, with the
// settings of a user who is signed in, as cmd/main does.
type daemon struct {
	lab
	bin, dir string
	path     string     // PATH of the program
	block    string     // file of the boot block, "" for none
	files    []*os.File // that it is started with
	cmd      *exec.Cmd
	done     chan struct{} // closed once it ended
}

func (l lab) daemon(path string, cfg Config) *daemon {
	l.t.Helper()
	self, err := os.Executable()
	if err != nil {
		l.t.Fatal(err)
	}
	d := &daemon{lab: l, bin: filepath.Join(filepath.Dir(self), "appvpn"), dir: l.t.TempDir(), path: path}
	if _, err := os.Stat(d.bin); err != nil {
		l.t.Fatalf("the program must be next to the tests: %v", err)
	}
	if err := os.Mkdir(d.file("apps"), 0o755); err != nil {
		l.t.Fatal(err)
	}
	if err := cfg.save(d.dir); err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() {
		d.kill()
		if l.t.Failed() {
			log, _ := os.ReadFile(d.file("log"))
			l.t.Logf("log of the program:\n%s", log)
		}
	})
	return d
}

// wireGuardFileAtHome starts a WireGuard server and returns the settings with its
// file.
func (l lab) wireGuardFileAtHome() Config {
	l.t.Helper()
	tc, b64 := l.wireGuardAtHome(51820), base64.StdEncoding.EncodeToString
	cfg := oneApp() // appUID
	cfg.Provider, cfg.Token = ProviderWireGuard, ""
	cfg.Conf = fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s\nDNS = %s\n[Peer]\nPublicKey = %s\nEndpoint = %s\n",
		b64(tc.PrivateKey), tc.Address, tc.DNS, b64(tc.PeerKey), tc.Endpoint)
	return cfg
}

func (d *daemon) file(name string) string { return filepath.Join(d.dir, name) }

func (d *daemon) command(args ...string) *exec.Cmd {
	d.t.Helper()
	log, err := os.OpenFile(d.file("log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { log.Close() })
	cmd := exec.Command(d.bin, append(args, "-state", d.dir)...)
	cmd.Env = append(os.Environ(), "PATH="+d.path)
	cmd.Stdout, cmd.Stderr, cmd.ExtraFiles = log, log, d.files
	return cmd
}

// launch starts the program and does not wait for anything.
func (d *daemon) launch() {
	d.t.Helper()
	os.Remove(d.file("sock")) // left by a kill: it tells when the rules are in place
	d.cmd = d.command("-socket", d.file("sock"), "-settings", "/dev/null", "-apps", d.file("apps"), "-boot-block", d.block)
	if err := d.cmd.Start(); err != nil {
		d.t.Fatal(err)
	}
	cmd, done := d.cmd, make(chan struct{})
	d.done = done
	go func() { cmd.Wait(); close(done) }()
}

func (d *daemon) wait(what string, ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	d.t.Fatalf("%s: not after 20 s", what)
}

// start returns when cmd/main start does: the socket is there.
func (d *daemon) start() {
	d.t.Helper()
	d.launch()
	d.wait("start", func() bool { _, err := os.Stat(d.file("sock")); return err == nil })
}

func (d *daemon) signal(s syscall.Signal) {
	d.t.Helper()
	d.cmd.Process.Signal(s)
	select {
	case <-d.done:
	case <-time.After(20 * time.Second):
		d.t.Fatalf("still running 20 s after %v", s)
	}
}

func (d *daemon) kill() {
	if d.cmd != nil {
		d.cmd.Process.Kill()
		<-d.done
	}
}

func (d *daemon) run(option string) {
	d.t.Helper()
	if err := d.command(option).Run(); err != nil {
		d.t.Fatalf("appvpn %s: %v", option, err)
	}
}

// ask calls the API as the FygoOS window does and returns the state.
func (d *daemon) ask(method, path string) (state string, err error) {
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", d.file("sock"))
		}}}
	req, err := http.NewRequest(method, "http://appvpn/app/appvpn"+path, strings.NewReader("{}"))
	if err != nil {
		return "", err
	}
	req.Header.Set(adminHeader, "true")
	req.Header.Set("X-Requested-With", requestedWith)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var v View
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s %s: %s, %v", method, path, resp.Status, err)
	}
	return v.Status.State, nil
}

func (d *daemon) connected() {
	d.t.Helper()
	d.wait("connected", func() bool { s, _ := d.ask("GET", "/api/state"); return s == StateConnected })
	d.expect("connected", appUID, "tcp4", "1.1.1.1:80", "tunnel")
	d.expect("connected", appUID, "udp4", "192.168.1.1:53", "tunnel")
}

func tunnelIndex() int {
	i, err := net.InterfaceByName(tunnelIf)
	if err != nil {
		return 0
	}
	return i.Index
}

// phase is a step in the life of the program, with the traffic on.
type phase struct {
	name string
	do   func()
}

// lifecycle runs every step that must keep the app protected, the first start
// excepted, and gives what came out during each to check.
func lifecycle(t *testing.T, path string, server func(lab) Config, check func(leakWatch, phase, leaks)) {
	l := newLab(t)
	d := l.daemon(path, server(l))
	w := l.watchLeaks()
	restart := func() { d.start(); d.connected() }
	replaced := func() {
		before := tunnelIndex()
		if _, err := d.ask("POST", "/api/reconnect"); err != nil {
			t.Fatal(err)
		}
		d.wait("new tunnel", func() bool { i := tunnelIndex(); return i != 0 && i != before })
		d.connected()
	}
	kill := func() { d.signal(syscall.SIGKILL) }

	// Nothing is promised before the first start: this window is only measured.
	w.home.read()
	begin := time.Now()
	d.start()
	ready := time.Since(begin)
	open := leaks{report: w.home.read()}
	window := open.LastApp.Sub(begin)
	t.Logf("NOT PROMISED, first start: %d packets of the app, the last one %d ms after the launch (start returned after %d ms)",
		open.of("app "), window.Milliseconds(), ready.Milliseconds())

	for _, p := range []phase{
		{name: "first start returned, until connected", do: d.connected},
		{name: "connected", do: func() { time.Sleep(3 * time.Second) }},
		{name: "reconnection", do: replaced},
		{name: "three reconnections at once", do: func() { d.ask("POST", "/api/reconnect"); d.ask("POST", "/api/reconnect"); replaced() }},
		{name: "stop", do: func() { d.signal(syscall.SIGTERM) }},
		{name: "start again", do: restart},
		{name: "kill -9, nothing after it", do: func() { kill(); time.Sleep(3 * time.Second) }},
		{name: "then the tunnel is lost", do: func() { l.sh("ip link del appvpn0") }},
		{name: "start after the kill", do: restart},
		{name: "kill -9, then -down", do: func() { kill(); d.run("-down") }},
		{name: "start after -down", do: restart},
		{name: "kill -9, then start", do: func() { kill(); restart() }},
		{name: "kill -9 during a reconnection, then -down", do: func() { d.ask("POST", "/api/reconnect"); kill(); d.run("-down") }},
		{name: "kill -9 at 12 moments of a start, with and without -down", do: func() {
			for i := range 12 {
				d.launch()
				time.Sleep(time.Duration(i) * 25 * time.Millisecond)
				kill()
				if i%2 == 1 {
					d.run("-down")
				}
			}
		}},
		{name: "start after these kills", do: restart},
		{name: "kill -9, settings unreadable, then -down and start", do: func() {
			kill()
			for _, name := range []string{configFile, configBackup} {
				if err := os.WriteFile(d.file(name), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			d.command("-down").Run() // reports the settings as an error
			d.start()
		}},
	} {
		check(w, p, w.during(p.do))
	}
	kill()
	d.run("-cleanup")
	w.expectEvery("cleanup, which opens the app on purpose", w.during(func() {}))
}

func TestNetnsNoPacketOfTheAppLeavesDuringTheLifeOfTheRealProgram(t *testing.T) {
	lifecycle(t, os.Getenv("PATH"), lab.wireGuardFileAtHome, func(w leakWatch, p phase, k leaks) {
		w.t.Helper()
		w.expectNone(p.name, k)
	})
}

// The same steps with a program that has no kill switch: its firewall rules and
// its "unreachable" routes are dropped on their way to the kernel. Each step
// must show a leak, or the test above proves nothing.
func TestNetnsTheSameLifeLeaksWithoutTheKillSwitch(t *testing.T) {
	dir := t.TempDir()
	for name, script := range map[string]string{
		"iptables-restore":  `sed -E '/^-A APPVPN_(KILL|POST) /d' | "$real" "$@"`,
		"ip6tables-restore": `sed -E '/^-A APPVPN_KILL6 /d' | "$real" "$@"`,
		"ip":                `case "$*" in *unreachable*) exit 0;; esac; exec "$real" "$@"`,
	} {
		real, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nreal="+real+"\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lifecycle(t, dir+":"+os.Getenv("PATH"), lab.wireGuardFileAtHome, func(w leakWatch, p phase, k leaks) {
		w.t.Helper()
		w.t.Logf("%s: %s", p.name, k)
		if k.of("app ") <= fewLeaks || k.byUID == 0 {
			w.t.Errorf("%s: no leak seen without the kill switch", p.name)
		}
	})
}
