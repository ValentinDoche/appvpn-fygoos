package appvpn

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// playOpenVPN is a client that only talks, as the first line of its
// configuration after the socket tells.
func playOpenVPN() {
	input, _ := io.ReadAll(os.Stdin)
	path := regexp.MustCompile(`^management "([^"]+)" unix\n(.*)`).FindStringSubmatch(string(input))
	play := path[2]
	switch play {
	case "exits at once":
		fmt.Println("Options error: canary")
		os.Exit(1)
	case "never comes":
		time.Sleep(time.Hour)
	case "sends someone else":
		cmd := exec.Command("/proc/self/exe")
		cmd.Env, cmd.Stdin = os.Environ(), strings.NewReader(strings.Replace(string(input), play, "connects", 1))
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		cmd.Run()
		return
	case "ignores the end", "lost, and ignores the end":
		signal.Ignore(syscall.SIGTERM)
	}
	conn, err := net.Dial("unix", path[1])
	if err != nil {
		panic(err)
	}
	say := func(lines ...string) { fmt.Fprint(conn, strings.Join(lines, "\r\n")+"\r\n") }
	if play == "leaves a child" {
		socket, _ := conn.(*net.UnixConn).File()
		child := exec.Command("/proc/self/exe")
		child.Env, child.ExtraFiles = []string{"APPVPN_HELPER=wait"}, []*os.File{socket}
		if err := child.Start(); err != nil {
			panic(err)
		}
		fmt.Printf("child %d\n", child.Process.Pid)
	}
	say(loginLines[:2]...)
	in := bufio.NewReader(conn)
	for released := false; ; {
		line, err := in.ReadString('\n')
		if err != nil {
			os.Exit(0) // as the real one does when its App VPN is gone
		}
		switch {
		case released || line != "hold release\n":
			continue // connectedLines asks for it again
		case play == "refused login":
			say(">PASSWORD:Verification Failed: 'Auth'")
		case play == "refused for now":
			say(">PASSWORD:Verification Failed: 'Auth' ['TEMP']")
		case play == "says nothing":
		case play == "lost, and ignores the end":
			say(append(connectedLines(), ">UPDOWN:DOWN")...)
		default:
			say(connectedLines()...)
		}
		released = true
		switch play {
		case "dies":
			// The lines ask for the login again. Gone before the answer, App VPN
			// could not write it, and would not read that the client connected.
			for !strings.HasPrefix(line, "password ") {
				if line, err = in.ReadString('\n'); err != nil {
					os.Exit(0)
				}
			}
			fmt.Println("[server] Inactivity timeout (--ping-restart), restarting canary")
			os.Exit(1)
		case "compressed":
			fmt.Println("Bad compression stub decompression header byte: 105")
		}
	}
}

// openVPNTest starts clients played by this test binary, as the current user.
func openVPNTest(t *testing.T) openVPNRunner {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(t.TempDir(), openVPNProgram)
	if err := os.Symlink(self, program); err != nil {
		t.Fatal(err)
	}
	return openVPNRunner{program: program, runDir: t.TempDir(), uid: os.Getuid(), env: []string{"APPVPN_HELPER=openvpn"}, account: noAccount}
}

// noAccount says that a user number is nobody's.
func noAccount(uid string) (*user.User, error) { return nil, errors.New("no user " + uid) }

func (r openVPNRunner) play(name string) (*openVPNClient, error) {
	return r.start(openVPNParams{config: name + "\n", username: "bob", password: "secret"})
}

func within(t *testing.T, what string, limit time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not after %s", what, limit)
		}
	}
}

func isDone(c <-chan struct{}) func() bool {
	return func() bool {
		select {
		case <-c:
			return true
		default:
			return false
		}
	}
}

// expectGone wants neither the process, even as a zombie, nor its folder.
func (r openVPNRunner) expectGone(t *testing.T, c *openVPNClient) {
	t.Helper()
	if c != nil {
		if _, err := os.Stat(fmt.Sprintf("/proc/%d", c.cmd.Process.Pid)); err == nil {
			t.Error("the process is still there")
		}
	}
	if left, err := os.ReadDir(r.runDir); err != nil || len(left) > 0 {
		t.Errorf("left: %v, %v", left, err)
	}
}

func TestAClientThatDoesNotStartIsAnErrorAndLeavesNothing(t *testing.T) {
	r := openVPNTest(t)
	for _, name := range []string{"exits at once", "sends someone else"} {
		c, err := r.play(name)
		if c != nil || !errors.Is(err, errClientBroken) || strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: %v", name, err)
		}
		r.expectGone(t, nil)
	}
	if left := children(t); left != "" {
		t.Errorf("left: %s", left)
	}
	missing := r
	missing.program += "-missing"
	if _, err := missing.play("connects"); !errors.Is(err, errClientBroken) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no program: %v", err)
	}
	if _, err := r.start(openVPNParams{config: "connects\n", username: "a\nb", password: "c"}); !errors.Is(err, errLoginUnusable) {
		t.Errorf("a login with a line break: %v", err)
	}
	r.expectGone(t, nil)
}

func TestAClientThatNeverComesIsKilled(t *testing.T) {
	r := openVPNTest(t)
	begin := time.Now()
	if _, err := r.play("never comes"); !errors.Is(err, errClientBroken) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(begin); d > openVPNStart+2*time.Second {
		t.Errorf("after %s", d)
	}
	r.expectGone(t, nil)
	if left := children(t); left != "" {
		t.Errorf("left: %s", left)
	}
}

// children lists the processes that this one started, zombies included.
func children(t *testing.T) string {
	t.Helper()
	var res []string
	paths, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		_, rest, _ := strings.Cut(string(data), ") ") // "pid (name) state parent"
		if f := strings.Fields(rest); len(f) > 1 && f[1] == fmt.Sprint(os.Getpid()) {
			res = append(res, string(data))
		}
	}
	return strings.Join(res, "")
}

func TestAClientConnectsThenEndsWhenAsked(t *testing.T) {
	r := openVPNTest(t)
	for name, limit := range map[string]time.Duration{"connects": time.Second, "ignores the end": openVPNStop + time.Second} {
		c, err := r.play(name)
		if err != nil {
			t.Fatal(err)
		}
		if left, _ := os.ReadDir(r.runDir); len(left) > 0 {
			t.Errorf("%s: the folder of the socket stays: %v", name, left)
		}
		within(t, name, time.Second, func() bool { return c.state().connected })
		if st := c.state(); st.ended != nil || st.link.address != netip.MustParseAddr("10.8.0.6") {
			t.Errorf("%s: %+v", name, st)
		}
		c.stop()
		c.stop()
		within(t, name+", end", limit, isDone(c.done))
		r.expectGone(t, c)
	}
}

func TestTheProcessThatEndsGivesItsCause(t *testing.T) {
	r := openVPNTest(t)
	for name, c := range map[string]struct {
		want error
		text string
	}{
		"refused login":             {errServerRefusedLogin, "refused the user name"},
		"refused for now":           {errNoHandshake, "refuses connections for now"},
		"dies":                      {errTunnelLost, "the server stopped answering"},
		"compressed":                {errServerCompresses, "uses compression"},
		"lost, and ignores the end": {errTunnelLost, "the tunnel went down"},
	} {
		k := kernel{openVPN: r, cleared: true}
		client, err := r.play(name)
		if err != nil {
			t.Fatal(err)
		}
		k.setClient(client)
		var st tunnelState
		within(t, name, openVPNStop+2*time.Second, func() bool { st, _ = k.tunnelState(); return st.ended != nil })
		if !errors.Is(st.ended, c.want) || !strings.Contains(st.ended.Error(), c.text) || strings.Contains(st.ended.Error(), "canary") {
			t.Errorf("%s: %v, want %v", name, st.ended, c.want)
		}
		r.expectGone(t, client)
	}
}

func TestANewClientWaitsForTheEndOfTheOneBefore(t *testing.T) {
	r := openVPNTest(t)
	k := &kernel{openVPN: r, cleared: true}
	first, err := r.play("ignores the end")
	if err != nil {
		t.Fatal(err)
	}
	k.setClient(first)
	within(t, "connected", time.Second, func() bool { return first.state().connected })
	fakeCommands(t, ipOnly(""))
	begin := time.Now()
	k.tunnelDown()
	if d := time.Since(begin); d > time.Second || isDone(first.done)() {
		t.Errorf("tunnelDown waited %s", d)
	}
	if err := k.tunnelUp(TunnelConfig{OpenVPN: &openVPNParams{config: "connects\n"}}); err != nil {
		t.Fatal(err)
	}
	if !isDone(first.done)() {
		t.Error("two clients at a time")
	}
	k.tunnelDown()
	k.close()
	if k.client != nil || k.ending != nil {
		t.Error("a client is left")
	}
	r.expectGone(t, first)
	if left := children(t); left != "" {
		t.Errorf("left: %s", left)
	}
}

func TestAChildThatKeepsTheSocketDoesNotHoldTheEndOfItsClient(t *testing.T) {
	r := openVPNTest(t)
	c, err := r.play("leaves a child")
	if err != nil {
		t.Fatal(err)
	}
	within(t, "connected", 2*time.Second, func() bool { return c.state().connected })
	var child int
	within(t, "its child", time.Second, func() bool { _, err := fmt.Sscanf(c.output.String(), "child %d", &child); return err == nil })
	t.Cleanup(func() { syscall.Kill(child, syscall.SIGKILL) })
	c.kill()
	within(t, "the end", openVPNLastWords+time.Second, isDone(c.done))
	if st := c.state(); !errors.Is(st.ended, errClientEnded) || !st.connected {
		t.Errorf("state %+v", st)
	}
	if err := syscall.Kill(child, 0); err != nil {
		t.Errorf("the child has ended, so this proves nothing: %v", err)
	}
}

// expectPrivate checks the socket of the client and its folder: only root and the
// client's user reach it, and only root changes the folder.
func (r openVPNRunner) expectPrivate(t *testing.T) {
	t.Helper()
	l, err := r.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer l.close()
	for path, want := range map[string]struct {
		mode     os.FileMode
		uid, gid int
	}{l.path: {os.ModeSocket | 0o600, r.uid, r.uid}, l.dir: {os.ModeDir | 0o710, 0, r.uid}} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want.mode {
			t.Errorf("%s: %v, want %v", path, info.Mode(), want.mode)
		}
		if st := info.Sys().(*syscall.Stat_t); os.Getuid() == 0 && (int(st.Uid) != want.uid || int(st.Gid) != want.gid) {
			t.Errorf("%s: belongs to %d:%d, want %d:%d", path, st.Uid, st.Gid, want.uid, want.gid)
		}
	}
}

func TestOnlyTheClientReachesItsSocket(t *testing.T) { openVPNTest(t).expectPrivate(t) }

func TestNoClientStartsWithTheUserNumberOfAnAccount(t *testing.T) {
	r := openVPNTest(t)
	asked := ""
	r.account = func(uid string) (*user.User, error) { asked = uid; return &user.User{Uid: uid}, nil }
	c, err := r.play("connects")
	if c != nil || !errors.Is(err, errClientBroken) || !strings.Contains(err.Error(), "belongs to someone") || asked != fmt.Sprint(r.uid) {
		t.Errorf("%v, asked for %q", err, asked)
	}
	r.expectGone(t, nil)
	if left := children(t); left != "" {
		t.Errorf("left: %s", left)
	}
	if newOpenVPNRunner().account == nil || newOpenVPNRunner().taken() {
		t.Error("the user number of the client is someone's here")
	}
}

// What it kills is in TestNetnsNothingOfThePreviousClientsStays.
func TestTheRemovalOfAnOldClientNeverKillsTheProgramsOfAnAccount(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("/proc/self/exe")
	cmd.Env = []string{"APPVPN_HELPER=wait"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	folder := filepath.Join(dir, openVPNRunName+"1")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	r := openVPNRunner{program: "/proc/self/exe", runDir: dir, uid: os.Getuid(), account: noAccount}
	if err := r.removeStrays(); err != nil {
		t.Error(err)
	}
	time.Sleep(50 * time.Millisecond)
	if isDone(done)() {
		t.Error("a program of this user was killed")
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder of the old client is still there")
	}
}
