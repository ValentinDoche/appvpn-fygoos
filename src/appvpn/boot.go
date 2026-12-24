//go:build linux

package appvpn

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"time"
)

const (
	bootTries = 3
	bootPause = time.Second // between two tries
	// bootTimeout: the network of the NAS waits for the block.
	bootTimeout = 25 * time.Second
)

var errBootTimeout = errors.New("the block took too long")

// Boot blocks the users of the file at path, before the network and App VPN
// start. The daemon then replaces the rules by its own, without a gap: they are
// those of a stop. No error when there is nobody to block.
func Boot(path string) error { return blockAtBoot(newKernel(), path) }

func blockAtBoot(n network, path string) error {
	b, err := readBootBlock(path)
	if err != nil {
		return err
	}
	if len(b.UIDs) == 0 {
		log.Print("boot: no app to block")
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- applyAtBoot(n, b) }()
	select {
	case err = <-done:
	case <-time.After(bootTimeout):
		err = errBootTimeout
	}
	if err != nil {
		return fmt.Errorf("the apps may not be blocked: %w", err)
	}
	return nil
}

func applyAtBoot(n network, b bootBlock) error {
	// App VPN may already run, with its tunnel: its rules are not ours to replace.
	if in, err := n.blockInPlace(b.UIDs); err == nil && in {
		log.Print("boot: the apps are already blocked")
		return nil
	}
	var err error
	for try := range bootTries {
		if try > 0 {
			time.Sleep(bootPause)
		}
		if err = n.apply(b.rules()); err == nil {
			log.Print("boot: the selected apps are blocked until App VPN starts")
			return nil
		}
		log.Printf("boot: %v", err)
	}
	return err
}

// Cleanup removes the tunnel, the routing rules and the firewall chains, and the
// file of the boot block ("" for none), which would block the apps again at the
// next start of the NAS.
func Cleanup(bootBlockFile string) error {
	err := newKernel().removeRules()
	if bootBlockFile != "" {
		err = errors.Join(err, bootBlock{}.save(bootBlockFile))
	}
	return err
}

// What the diagnostics say of the block, when App VPN started.
const (
	bootNotExpected = "not expected"
	bootInPlace     = "in place"
	bootMissing     = "NOT in place"
	bootUnknown     = "not known"
)

// bootState is what the Manager knows of the block of the start.
type bootState struct {
	atStart string // one of the above, "" before Start
	saveErr error  // the file could not be brought up to date: tick tries again
	// restore: the settings are lost and the block was not in place. The rules of
	// lostUIDsLocked are to be applied.
	restore bool
}

// checkBootBlockLocked looks for the block of the start, before the rules change,
// and returns who it is for; with mu held.
func (m *Manager) checkBootBlockLocked() bootBlock {
	if m.opts.BootBlock == "" {
		return bootBlock{}
	}
	b, err := readBootBlock(m.opts.BootBlock)
	if err != nil {
		log.Printf("boot block: %v", err)
		m.boot.atStart = bootUnknown
		return bootBlock{}
	}
	if len(b.UIDs) == 0 {
		m.boot.atStart = bootNotExpected
		return b
	}
	m.netMu.Lock()
	in, err := m.net.blockInPlace(b.UIDs)
	m.netMu.Unlock()
	switch {
	case err != nil:
		log.Printf("boot block: %v", err)
		m.boot.atStart = bootUnknown
	case in:
		m.boot.atStart = bootInPlace
	default:
		log.Print("boot block: the apps were not blocked before App VPN started")
		m.boot.atStart = bootMissing
	}
	return b
}

// saveBootBlockLocked brings the file up to date with the settings; with mu held.
// Never while they are lost: the file is what still protects the apps. A failure
// does not undo the change of the user, tick tries again.
func (m *Manager) saveBootBlockLocked() {
	if m.opts.BootBlock == "" || m.lost {
		return
	}
	err := m.cfg.bootBlock().save(m.opts.BootBlock)
	switch {
	case err != nil && (m.boot.saveErr == nil || m.boot.saveErr.Error() != err.Error()):
		log.Printf("boot block: %v", err)
	case err == nil && m.boot.saveErr != nil:
		log.Print("boot block: saved after a failure")
	}
	m.boot.saveErr = err
}

// lostUIDsLocked returns the users that were protected when the settings were
// lost: those of the rules in place, and those of the block of the start, whose
// rules may be gone; with mu held.
func (m *Manager) lostUIDsLocked() ([]int, error) {
	uids, err := m.net.ruleUIDs()
	if err != nil {
		return nil, fmt.Errorf("read the rules in place: %w", err)
	}
	if m.opts.BootBlock == "" {
		return uids, nil
	}
	b, err := readBootBlock(m.opts.BootBlock)
	if err != nil {
		log.Printf("boot block: %v", err) // the rules are all that is known
	}
	return uniqueUIDs(slices.Concat(uids, b.UIDs)), nil
}

// raiseJumpsLocked puts our jumps back above the rules that other programs added
// since the start of the NAS; with mu held. On failure tick tries again.
func (m *Manager) raiseJumpsLocked() {
	m.netMu.Lock()
	err := m.net.raiseJumps()
	m.netMu.Unlock()
	if err != nil && !m.raiseJumps {
		log.Printf("network rules: cannot put them first: %v", err)
	}
	m.raiseJumps = err != nil
}

// text is the line of the diagnostics. file is Options.BootBlock.
func (b bootState) text(file string) string {
	if file == "" {
		return "off"
	}
	content := "no file"
	switch saved, err := readBootBlock(file); {
	case err != nil:
		content = "file unreadable"
	case len(saved.UIDs) > 0:
		content = "file present"
	}
	if b.saveErr != nil {
		content += ", not up to date"
	}
	return content + "; when App VPN started: " + orNone(b.atStart)
}
