package appvpn

// What App VPN sets on its own process, for the programs that it starts.

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

const firstFile = 3 // after the standard input, output and error

// PrepareProcess comes first in main. No program that App VPN starts gets a file
// that App VPN was started with, and neither they nor App VPN leave their memory,
// which has keys and passwords, in a core file.
func PrepareProcess() error {
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{}); err != nil {
		return fmt.Errorf("core files: %w", err)
	}
	files, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return fmt.Errorf("open files: %w", err)
	}
	for _, f := range files {
		if n, err := strconv.Atoi(f.Name()); err == nil && n >= firstFile {
			syscall.CloseOnExec(n)
		}
	}
	return nil
}

// noNewPrivileges keeps what the calling thread starts from getting any right, by
// a program with the setuid bit or with capabilities. It can't be undone: the
// caller has locked the thread, and never unlocks it.
func noNewPrivileges() error {
	const setNoNewPrivs = 38 // PR_SET_NO_NEW_PRIVS
	if _, _, errno := syscall.RawSyscall6(syscall.SYS_PRCTL, setNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("no_new_privs: %w", errno)
	}
	return nil
}
