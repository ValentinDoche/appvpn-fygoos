package appvpn

import (
	"errors"
	"io/fs"
	"os/exec"
	"testing"
)

func TestTheErrorOfABatchKeepsItsTextOnOneLineAndEveryCause(t *testing.T) {
	var b batch
	b.add(nil)
	if err := b.err(); err != nil {
		t.Fatalf("nothing failed: %v", err)
	}
	b.add(fs.ErrPermission)
	if err := b.err(); err.Error() != "1 network commands failed: permission denied" {
		t.Errorf("one error: %v", err)
	}
	var other batch
	other.add(errors.New("50% of the table"))
	b.add(other.err())
	b.run("appvpn-no-such-program")
	err := b.err()
	missing := run("appvpn-no-such-program")
	if want := "3 network commands failed: permission denied; 1 network commands failed: 50% of the table; " + missing.Error(); err.Error() != want {
		t.Errorf("text %q, want %q", err, want)
	}
	if program := (*exec.Error)(nil); !errors.Is(err, fs.ErrPermission) || !errors.Is(err, exec.ErrNotFound) || !errors.As(err, &program) {
		t.Errorf("a cause is lost: %#v", err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Error("a cause that is not there is found")
	}
}
