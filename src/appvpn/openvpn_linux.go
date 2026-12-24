package appvpn

// The OpenVPN client as a process: one for each attempt to connect.
//
// It guarantees that the client never runs as root nor with a capability, that
// neither it nor what it starts can get one, that it opens only the interface made
// for it, that nobody else can answer in its place on the management socket, that
// it ends with App VPN (killed too), and that nothing of a previous one runs when
// it starts.

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// openVPNUser is the user of the client, by number only: nobody has it. It is
	// above the ranges of the system, of the containers and of the directories.
	openVPNUser = 2_000_005_180
	// openVPNStart is how long a client may take to come to its socket.
	openVPNStart = 5 * time.Second
	// openVPNStop is how long it may take to end. It tells the server first, which
	// takes a little more than a second over UDP.
	openVPNStop = 2 * time.Second
	// openVPNLastWords is how long its socket is still read once it has ended.
	openVPNLastWords = 500 * time.Millisecond
	openVPNRunName   = "appvpn-openvpn-"
	openVPNOutput    = 8 << 10 // kept of what it prints
)

// openVPNProgram is the name of the client of this machine, in our own folder.
const openVPNProgram = "openvpn-" + runtime.GOARCH

// openVPNRunner starts the clients. The tests, which are not root, change it.
type openVPNRunner struct {
	program string // path of the client
	runDir  string // where the folder of the socket is made
	uid     int
	env     []string
	// account finds who has a user number, with an error when it is nobody.
	account func(uid string) (*user.User, error)
}

func newOpenVPNRunner() openVPNRunner {
	r := openVPNRunner{runDir: "/run", uid: openVPNUser, env: []string{}, account: user.LookupId}
	if self, err := os.Executable(); err == nil {
		r.program = filepath.Join(filepath.Dir(self), openVPNProgram) // never looked for in PATH
	}
	return r
}

// taken reports whether the user of the client is someone's.
func (r openVPNRunner) taken() bool {
	_, err := r.account(strconv.Itoa(r.uid))
	return err == nil
}

// openVPNClient is a client that was started.
type openVPNClient struct {
	cmd      *exec.Cmd
	output   lastOutput
	stopping sync.Once
	exited   chan struct{} // closed once the process ended, and was waited for
	m        *management
	done     chan struct{} // closed once end is known
	end      managementState
}

// start runs a client and talks to it. The interface must be there. The caller
// has made sure that the previous client ended.
func (r openVPNRunner) start(p openVPNParams) (*openVPNClient, error) {
	if r.taken() {
		return nil, fmt.Errorf("%w: its user number %d belongs to someone", errClientBroken, r.uid)
	}
	session, err := newSession(p.username, p.password, readOwnNetworks)
	if err != nil {
		return nil, err
	}
	// Root opens the program: the client's user may not be allowed to reach our
	// folder. It is run through this file.
	program, err := os.Open(r.program)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errClientBroken, err)
	}
	defer program.Close()
	l, err := r.listen()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errClientBroken, err)
	}
	defer l.close()
	input, err := openVPNInput(p.config, l.path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errClientBroken, err)
	}

	c := &openVPNClient{exited: make(chan struct{}), done: make(chan struct{})}
	c.cmd = &exec.Cmd{Path: "/proc/self/fd/3", Args: []string{openVPNProgram, "--config", "stdin"}, ExtraFiles: []*os.File{program},
		Env: r.env, Dir: "/", Stdin: strings.NewReader(input), Stdout: &c.output, Stderr: &c.output, WaitDelay: time.Second,
		SysProcAttr: &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}}
	if os.Getuid() == 0 {
		// Without any group. Going from root to another user drops every capability.
		c.cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(r.uid), Gid: uint32(r.uid)}
	}
	started := make(chan error)
	go func() {
		// The death signal follows the thread that started the client, not the
		// program: this one stays until the client ends. It is not unlocked, so that
		// it ends with this function: the client takes no_new_privs from it, and
		// nothing else should. So no other program that App VPN starts may have a death
		// signal: its thread could be this one.
		runtime.LockOSThread()
		err := noNewPrivileges()
		if err == nil {
			err = c.cmd.Start()
		}
		started <- err
		if err == nil {
			c.cmd.Wait() //nolint:errcheck // the cause comes from the socket and from what it prints
			close(c.exited)
		}
	}()
	if err := <-started; err != nil {
		return nil, fmt.Errorf("%w: %w", errClientBroken, err)
	}
	conn, err := l.accept(c)
	if err != nil {
		c.kill()
		if cause := clientFailure(c.output.String()); cause != nil {
			err = cause
		}
		return nil, err
	}
	c.m = serveManagement(conn, session)
	go c.watch()
	return c, nil
}

// watch gives the cause of the end once the client has ended. The socket tells
// it, or what the client printed.
func (c *openVPNClient) watch() {
	select {
	case <-c.exited:
		select {
		case <-c.m.done:
		case <-time.After(openVPNLastWords): // something that it started still has the socket
			c.m.conn.Close()
			<-c.m.done
		}
	case <-c.m.done: // it left the socket, or was silent for too long
		c.stop()
		<-c.exited
	}
	st := c.m.state()
	if errors.Is(st.ended, errClientEnded) {
		if cause := clientFailure(c.output.String()); cause != nil {
			st.ended = cause
		}
	}
	c.end = st
	close(c.done)
}

// state is what the client says. ended is set only once the process has ended:
// it is not known why before. link stays.
func (c *openVPNClient) state() managementState {
	select {
	case <-c.done:
		return c.end
	default:
	}
	st := c.m.state()
	if st.ended == nil && c.output.has(compressedPacket) {
		// It would stay connected, without any packet for the apps.
		c.m.end(errServerCompresses)
		st = c.m.state()
	}
	if st.ended != nil {
		c.stop()
	}
	return st
}

// stop asks the client to end and returns at once. One that takes too long is
// killed. The signals go to our own child, not waited for yet: its number can't
// be the one of another program.
func (c *openVPNClient) stop() {
	c.stopping.Do(func() {
		c.cmd.Process.Signal(syscall.SIGTERM) //nolint:errcheck // it may have ended
		go func() {
			select {
			case <-c.exited:
			case <-time.After(openVPNStop):
				c.kill()
			}
		}()
	})
}

// kill returns once the client is gone.
func (c *openVPNClient) kill() {
	c.cmd.Process.Kill() //nolint:errcheck // it may have ended
	<-c.exited
}

// openVPNListener is the management socket, in a folder that only root and the
// client's user can enter, and only root can change.
type openVPNListener struct {
	*net.UnixListener
	dir, path string
	uid       int
}

func (r openVPNRunner) listen() (*openVPNListener, error) {
	dir, err := os.MkdirTemp(r.runDir, openVPNRunName)
	if err != nil {
		return nil, err
	}
	l := &openVPNListener{dir: dir, path: filepath.Join(dir, "m"), uid: r.uid}
	fail := func(err error) (*openVPNListener, error) {
		l.close()
		return nil, err
	}
	if l.UnixListener, err = net.ListenUnix("unix", &net.UnixAddr{Name: l.path, Net: "unix"}); err != nil {
		return fail(err)
	}
	if err := errors.Join(os.Chmod(l.path, 0o600), os.Chmod(dir, 0o710)); err != nil {
		return fail(err)
	}
	if os.Getuid() == 0 {
		if err := errors.Join(os.Chown(l.path, r.uid, r.uid), os.Chown(dir, 0, r.uid)); err != nil {
			return fail(err)
		}
	}
	return l, nil
}

// close also removes the folder: a client comes once.
func (l *openVPNListener) close() {
	if l.UnixListener != nil {
		l.UnixListener.Close()
	}
	os.RemoveAll(l.dir)
}

// accept waits for the client, and for it alone.
func (l *openVPNListener) accept(c *openVPNClient) (net.Conn, error) {
	if err := l.SetDeadline(time.Now().Add(openVPNStart)); err != nil {
		return nil, fmt.Errorf("%w: %w", errClientBroken, err)
	}
	accepted := make(chan struct{})
	defer close(accepted)
	go func() {
		select {
		case <-c.exited:
			l.SetDeadline(time.Now()) //nolint:errcheck // the deadline above stays
		case <-accepted:
		}
	}()
	conn, err := l.AcceptUnix()
	if err != nil {
		return nil, fmt.Errorf("%w: it did not start", errClientBroken)
	}
	raw, err := conn.SyscallConn()
	var peer *syscall.Ucred
	if err == nil {
		var cerr error
		err = raw.Control(func(fd uintptr) {
			peer, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		})
		err = errors.Join(err, cerr)
	}
	if err != nil || int(peer.Pid) != c.cmd.Process.Pid || int(peer.Uid) != l.uid {
		conn.Close()
		return nil, fmt.Errorf("%w: someone else came to its socket", errClientBroken)
	}
	return conn, nil
}

// lastOutput keeps the end of what the client prints. Never logged: it names
// servers, certificates and addresses.
type lastOutput struct {
	mu   sync.Mutex
	text []byte
}

func (o *lastOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.text = append(o.text, p...)
	if extra := len(o.text) - openVPNOutput; extra > 0 {
		o.text = slices.Delete(o.text, 0, extra)
	}
	return len(p), nil
}

func (o *lastOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.text)
}

func (o *lastOutput) has(text string) bool { return strings.Contains(o.String(), text) }

// removeStrays kills what a previous client left, and removes the folders of the
// sockets. A client normally dies with App VPN, but not what it may have started.
func (r openVPNRunner) removeStrays() error {
	errs := []error{r.killAll()}
	dirs, _ := filepath.Glob(filepath.Join(r.runDir, openVPNRunName+"*")) // the pattern is valid
	for _, dir := range dirs {
		errs = append(errs, os.RemoveAll(dir))
	}
	return errors.Join(errs...)
}

// killAll kills every process of the client's user, whatever it runs, and returns
// once none is left. The caller has no client running. Each process is held (pidfd)
// before it is looked at again: the signal can't reach one that took its number.
func (r openVPNRunner) killAll() error {
	if r.uid != openVPNUser || r.taken() {
		return nil // the processes of someone
	}
	for end := time.Now().Add(openVPNStop); ; time.Sleep(10 * time.Millisecond) {
		left := false
		paths, _ := filepath.Glob("/proc/[0-9]*") // the pattern is valid
		for _, path := range paths {
			if !r.owns(path) {
				continue
			}
			left = true
			pid, _ := strconv.Atoi(filepath.Base(path))
			p, err := os.FindProcess(pid)
			if err != nil {
				continue // looked at again
			}
			if r.owns(path) {
				p.Kill() //nolint:errcheck // looked at again
			}
			p.Release()
		}
		if !left {
			return nil
		}
		if time.Now().After(end) {
			return errors.New("an old OpenVPN client does not end")
		}
	}
}

// owns reports whether the process of this /proc folder runs with the client's
// user as any of its user numbers. One that has ended does not count, though it
// stays until its parent looks at it.
func (r openVPNRunner) owns(proc string) bool {
	status, err := os.ReadFile(filepath.Join(proc, "status"))
	if err != nil {
		return false
	}
	owned := false
	for line := range strings.Lines(string(status)) {
		name, value, _ := strings.Cut(line, ":")
		switch f := strings.Fields(value); name {
		case "State":
			if len(f) > 0 && (f[0] == "Z" || f[0] == "X") {
				return false
			}
		case "Uid":
			owned = slices.Contains(f, strconv.Itoa(r.uid))
		}
	}
	return owned
}

// addTun creates the interface that this user, and no other but root, may open
// without any capability. It stays when the client ends: its routes and rules go
// on taking the apps' packets, which are dropped.
func (r openVPNRunner) addTun() error {
	if err := run("ip", "tuntap", "add", "dev", tunnelIf, "mode", "tun", "user", strconv.Itoa(r.uid)); err != nil {
		return err
	}
	// Unlike WireGuard's, it would get an address of its own (fe80::) and send
	// from it. Nothing uses IPv6 in the tunnel.
	err := os.WriteFile("/proc/sys/net/ipv6/conf/"+tunnelIf+"/disable_ipv6", []byte("1"), 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // no IPv6 in this kernel
	}
	return err
}
