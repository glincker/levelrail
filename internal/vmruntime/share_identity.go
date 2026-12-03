package vmruntime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ShareIdentity names the folder object at path, so a different folder put there later is told apart.
func ShareIdentity(path string) (string, error) {
	// ref: fa4c1e4a050f
	fi, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errors.New("not a folder")
	}
	return fileIdentity(fi)
}

// PinShares re-resolves every share right before use and returns settings that carry the resolved
// paths. It fails when a path no longer leads to the folder that was shared.
func (s Settings) PinShares() (Settings, error) {
	s.Shares = slices.Clone(s.Shares)
	for i, sh := range s.Shares {
		again := fmt.Sprintf("remove it with `vm share rm %s` and add it again", sh.GuestPath)
		resolved, err := filepath.EvalSymlinks(sh.HostPath)
		if err != nil {
			return s, fmt.Errorf("share %q cannot be resolved (%s): %w", sh.HostPath, again, err)
		}
		if resolved != sh.HostPath {
			return s, fmt.Errorf("share %q now goes through a symlink to %q; %s", sh.HostPath, resolved, again)
		}
		id, err := ShareIdentity(resolved)
		if err != nil {
			return s, fmt.Errorf("share %q cannot be checked (%s): %w", sh.HostPath, again, err)
		}
		if id != sh.Identity {
			return s, fmt.Errorf("share %q is not the folder that was shared; %s", sh.HostPath, again)
		}
		s.Shares[i].HostPath = resolved
	}
	return s, nil
}
