package vmruntime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/glincker/levelrail/internal/vmruntime/lima"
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

// NeedsShareIdentity reports shares stored before identities were recorded.
func (s Settings) NeedsShareIdentity() bool {
	return slices.ContainsFunc(s.Shares, func(sh Share) bool { return sh.Identity == "" })
}

// AdoptShareIdentities records the identity of such shares once they pass every share check.
// From then on a different folder at the same path is refused.
func (s *Settings) AdoptShareIdentities(l lima.Limits) error {
	found := map[int]string{}
	for i, sh := range s.Shares {
		if sh.Identity != "" {
			continue
		}
		again := fmt.Sprintf("remove it with `vm share rm %s` and add it again", sh.GuestPath)
		resolved, err := filepath.EvalSymlinks(sh.HostPath)
		if err != nil {
			return fmt.Errorf("share %q cannot be resolved (%s): %w", sh.HostPath, again, err)
		}
		if resolved != sh.HostPath {
			return fmt.Errorf("share %q goes through a symlink to %q; %s", sh.HostPath, resolved, again)
		}
		if found[i], err = ShareIdentity(resolved); err != nil {
			return fmt.Errorf("share %q cannot be checked (%s): %w", sh.HostPath, again, err)
		}
	}
	if err := s.Validate(l); err != nil {
		return err
	}
	for i, id := range found {
		sh := s.Shares[i]
		if after, err := ShareIdentity(sh.HostPath); err != nil || after != id {
			return fmt.Errorf("share %q changed while it was checked", sh.HostPath)
		}
		s.Shares[i].Identity = id
		if s.Applied == nil {
			continue
		}
		// The running instance's record follows, so this is not reported as a pending change.
		for j, a := range s.Applied.Shares {
			if a == sh {
				s.Applied.Shares[j].Identity = id
			}
		}
	}
	return nil
}
