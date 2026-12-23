package appvpn

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	logFile       = "server.log" // the shell opens it (LOG_FILE in cmd/common)
	maxLogSize    = 1 << 20
	logCheckEvery = time.Minute
)

// logFiles lists the log and the older ones, newest first.
var logFiles = [...]string{logFile, logFile + ".1", logFile + ".2"}

var errNotAFile = errors.New("not a regular file")

// KeepLog keeps the log files of dir private and small until ctx is done. A
// failure is logged once and never stops the server.
func KeepLog(ctx context.Context, dir string) {
	if err := makeLogsPrivate(dir); err != nil {
		log.Printf("log files: %v", err)
	}
	ticker := time.NewTicker(logCheckEvery)
	defer ticker.Stop()
	keepLog(ctx, dir, ticker.C)
}

// keepLog checks the size now, then at every tick.
func keepLog(ctx context.Context, dir string, ticks <-chan time.Time) {
	failed := false
	for {
		err := rotateLog(dir, maxLogSize)
		if err != nil && !failed {
			log.Printf("log rotation: %v", err)
		}
		failed = err != nil
		select {
		case <-ctx.Done():
			return
		case <-ticks:
		}
	}
}

// makeLogsPrivate fixes the files made by older versions, with the shell's
// default mode.
func makeLogsPrivate(dir string) error {
	var errs []error
	for _, name := range logFiles {
		if err := makePrivate(filepath.Join(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func makePrivate(path string) error {
	f, err := openLog(path, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Chmod(0o600)
}

// openLog opens an existing log file, never through a link: the server is root,
// and would change or read any file of the NAS.
func openLog(path string, flag int) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", path, errNotAFile)
	}
	f, err := os.OpenFile(path, flag|noFollow, 0)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !os.SameFile(before, st) {
		f.Close()
		return nil, errors.Join(fmt.Errorf("%s changed: %w", path, errNotAFile), err)
	}
	return f, nil
}

func truncateLog(path string) error {
	f, err := openLog(path, os.O_WRONLY)
	if err != nil {
		return err
	}
	return errors.Join(f.Truncate(0), f.Close())
}

// rotateLog copies a log of maxSize or more to server.log.1, then empties it.
// The log is never renamed: the server and its panics write to a descriptor
// opened by the shell, which would follow the renamed file. The shell opened it
// to append, so the next line goes to the start of the emptied file. A line
// written between the copy and the truncate is lost.
func rotateLog(dir string, maxSize int64) error {
	path := filepath.Join(dir, logFile)
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // not started by cmd/main
	}
	if err != nil || st.Size() < maxSize {
		return err
	}
	// Complete before anything moves: a full disk costs no older log.
	tmp := path + ".tmp"
	defer os.Remove(tmp)
	// Twice the limit: a log that grew before there was a rotation is cut.
	if err := copyLogEnd(tmp, path, 2*maxSize); err != nil {
		return fmt.Errorf("copy %s: %w", logFile, err)
	}
	if err := os.Rename(filepath.Join(dir, logFiles[1]), filepath.Join(dir, logFiles[2])); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, logFiles[1])); err != nil {
		return err
	}
	return truncateLog(path)
}

// copyLogEnd copies the last lines of src, about size bytes, to a new private
// file. One left by an interrupted rotation is removed first.
func copyLogEnd(dst, src string, size int64) error {
	in, err := openLogEnd(src, size)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY|noFollow, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// logEnd reads the end of a log file.
type logEnd struct {
	*bufio.Reader
	io.Closer
}

// openLogEnd opens a log at its last size bytes, from the start of a line: half
// an address or half a key would not be recognised by the diagnostics.
func openLogEnd(path string, size int64) (logEnd, error) {
	f, err := openLog(path, os.O_RDONLY)
	if err != nil {
		return logEnd{}, err
	}
	r := logEnd{bufio.NewReader(f), f}
	st, err := f.Stat()
	if err == nil && st.Size() > size {
		if _, err = f.Seek(-size, io.SeekEnd); err == nil {
			for err = bufio.ErrBufferFull; errors.Is(err, bufio.ErrBufferFull); {
				_, err = r.ReadSlice('\n')
			}
			if errors.Is(err, io.EOF) {
				err = nil // one endless line: nothing to keep
			}
		}
	}
	if err != nil {
		f.Close()
		return logEnd{}, err
	}
	return r, nil
}
