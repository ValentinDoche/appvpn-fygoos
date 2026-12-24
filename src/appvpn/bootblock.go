package appvpn

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// bootBlock is who must be blocked from the start of the NAS, before the volume
// that holds the settings is there. App VPN keeps it in a file of the system disk,
// that "appvpn -boot" reads: no secret in it. No user: nobody, and no file.
type bootBlock struct {
	Version int   `json:"version"`
	UIDs    []int `json:"uids"`
}

// bootBlockVersion is raised only when an older "appvpn -boot" would misread the
// file.
const bootBlockVersion = 1

// maxUID is the last user: the next number means none.
const maxUID = 1<<32 - 2

// bootBlock returns the users that a stop of App VPN leaves blocked.
func (c Config) bootBlock() bootBlock {
	b := bootBlock{Version: bootBlockVersion}
	if c.blocksWhenStopped() {
		b.UIDs = uniqueUIDs(c.uidList())
	}
	return b
}

// rules are those of a stop: no tunnel, no forwarded port.
func (b bootBlock) rules() firewallRules {
	return firewallRules{uids: b.UIDs, killSwitch: true, blockIPv6: true}
}

// readBootBlock reads the file; without a file, there is nobody to block.
func readBootBlock(path string) (bootBlock, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return bootBlock{}, nil
	}
	if err != nil {
		return bootBlock{}, err
	}
	var b bootBlock
	if err := json.Unmarshal(data, &b); err != nil {
		return bootBlock{}, fmt.Errorf("%s: %w", path, err)
	}
	if b.Version != bootBlockVersion {
		return bootBlock{}, fmt.Errorf("%s: version %d is not known", path, b.Version)
	}
	if len(b.UIDs) == 0 || slices.ContainsFunc(b.UIDs, func(uid int) bool { return uid <= 0 || uid > maxUID }) {
		return bootBlock{}, fmt.Errorf("%s: bad users %v", path, b.UIDs)
	}
	return b, nil
}

// errSettingsGone: App VPN had apps to block, and has no settings at all any more.
var errSettingsGone = fmt.Errorf("%w: they are gone, but there are apps to block", ErrConfigUnreadable)

// checkGone tells settings that are gone from a user who never signed in: only a
// sign-in makes the file at path, and a sign-out removes it. One that can't be read
// counts too: it was written for someone.
func checkGone(path string) error {
	if b, err := readBootBlock(path); err != nil || len(b.UIDs) > 0 {
		return errSettingsGone
	}
	return nil
}

// save writes the file, or removes it when there is nobody to block. A file that
// is already right is not written again.
func (b bootBlock) save(path string) error {
	if len(b.UIDs) == 0 {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return errors.Join(err, syncDir(filepath.Dir(path)))
	}
	if old, err := readBootBlock(path); err == nil && slices.Equal(old.UIDs, b.UIDs) {
		return nil
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return writeSynced(filepath.Dir(path), filepath.Base(path), data)
}
