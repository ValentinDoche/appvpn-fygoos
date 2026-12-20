//go:build linux

package appvpn

import (
	"fmt"
	"os/exec"
	"strings"
)

// run runs ip, iptables or ip6tables and reports its output on failure.
func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// runAll runs each command and joins the errors.
type batch struct{ errs []string }

func (b *batch) run(name string, args ...string) {
	if err := run(name, args...); err != nil {
		b.errs = append(b.errs, err.Error())
	}
}

func (b *batch) err() error {
	if len(b.errs) == 0 {
		return nil
	}
	return fmt.Errorf("%d network commands failed: %s", len(b.errs), strings.Join(b.errs, "; "))
}

// remove runs a command that undoes something which may not exist: its
// failure only means there was nothing to remove.
func remove(name string, args ...string) bool {
	return exec.Command(name, args...).Run() == nil
}
