package appvpn

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// commandTimeout stops a command that hangs; longer than lockWait.
	commandTimeout = 15 * time.Second
	// lockWait: seconds iptables waits for its lock, held by another
	// program (Docker, Tailscale) changing its own rules.
	lockWait = "5"
)

// output runs ip, iptables or ip6tables (or their -restore form, which reads
// stdin) and returns what it prints; its error output is in the error.
func output(stdin, name string, args ...string) (string, error) {
	if name != "ip" {
		args = append([]string{"-w", lockWait}, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	var stdout, stderr strings.Builder
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		err = fmt.Errorf("stopped after %s: %w", commandTimeout, ctx.Err())
	}
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// run runs a command and reports its error output on failure.
func run(name string, args ...string) error {
	_, err := output("", name, args...)
	return err
}

// batch runs each command and joins the errors, on one line. The causes stay:
// errors.Is and errors.As find each of them.
type batch struct{ errs []error }

func (b *batch) run(name string, args ...string) {
	b.add(run(name, args...))
}

func (b *batch) add(err error) {
	if err != nil {
		b.errs = append(b.errs, err)
	}
}

func (b *batch) err() error {
	if len(b.errs) == 0 {
		return nil
	}
	// Not errors.Join: its text has one line per error, and the log one per event.
	args := []any{len(b.errs)}
	for _, err := range b.errs {
		args = append(args, err)
	}
	return fmt.Errorf("%d network commands failed: %w"+strings.Repeat("; %w", len(b.errs)-1), args...)
}

// remove runs a command that undoes something which may not exist: its
// failure only means there was nothing to remove.
func remove(name string, args ...string) bool {
	return run(name, args...) == nil
}

// exists runs an iptables -C (rule) or -S (chain) check. Only exit code 1
// means "no such rule" or "no such chain":
// anything else (lock, timeout) is an error, so that a rule is never added
// twice.
func exists(name string, args ...string) (bool, error) {
	err := run(name, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}
