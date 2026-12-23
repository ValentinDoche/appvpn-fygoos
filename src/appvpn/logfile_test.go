package appvpn

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func readState(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheLogKeepsAFixedNumberOfPrivateFiles(t *testing.T) {
	dir := t.TempDir()
	// As the shell does: opened once, to append, and never again.
	f, err := os.OpenFile(filepath.Join(dir, logFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := makeLogsPrivate(dir); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"one\n", "two\n", "three\n", "four\n", "five\n"} {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
		if line == "five\n" {
			break
		}
		if err := rotateLog(dir, 3); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{logFiles[0]: "five\n", logFiles[1]: "four\n", logFiles[2]: "three\n"} {
		if got := readState(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(logFiles) {
		t.Errorf("files: %v, %v", entries, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for _, e := range entries {
		if st, err := e.Info(); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v, want 0600 (%v)", e.Name(), st.Mode().Perm(), err)
		}
	}
}

func TestASmallLogIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	if err := rotateLog(dir, 10); err != nil {
		t.Errorf("no log: %v", err)
	}
	writeState(t, dir, logFile, "short\n")
	if err := rotateLog(dir, 10); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, dir, logFile); got != "short\n" {
		t.Errorf("log = %q", got)
	}
}

func TestAHugeOldLogIsCutAtTheStartOfALine(t *testing.T) {
	dir := t.TempDir()
	writeState(t, dir, logFile, strings.Repeat("0123456789\n", 1000)+"last\n")
	if err := rotateLog(dir, 20); err != nil {
		t.Fatal(err)
	}
	if got, want := readState(t, dir, logFiles[1]), strings.Repeat("0123456789\n", 3)+"last\n"; got != want {
		t.Errorf("kept %q, want %q", got, want)
	}
}

func TestALogThatCannotBeRotatedDoesNotStopTheServer(t *testing.T) {
	dir := t.TempDir()
	content := strings.Repeat("x", maxLogSize) + "\n"
	writeState(t, dir, logFile, content)
	writeState(t, dir, logFiles[1], "older\n")
	if err := os.MkdirAll(filepath.Join(dir, logFiles[2], "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)

	ctx, cancel := context.WithCancel(context.Background())
	ticks, done := make(chan time.Time), make(chan struct{})
	go func() {
		defer close(done)
		keepLog(ctx, dir, ticks)
	}()
	for range 3 { // each one is only received after a check
		ticks <- time.Now()
	}
	cancel()
	<-done

	if got := strings.Count(out.String(), "log rotation: "); got != 1 {
		t.Errorf("logged %d times, want once:\n%s", got, out.String())
	}
	if readState(t, dir, logFile) != content || readState(t, dir, logFiles[1]) != "older\n" {
		t.Error("a failed rotation lost log lines")
	}
	if _, err := os.Stat(filepath.Join(dir, logFile+".tmp")); err == nil {
		t.Error("the copy was left behind")
	}
}
