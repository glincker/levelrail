package cliupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Actions reported by Rollback.
const (
	ActionWouldRollback = "would-roll-back"
	ActionRolledBack    = "rolled-back"
)

// AliasName is the short command installed next to the long one.
const AliasName = "lrail"

// ErrNoBackup means there is no previous binary to go back to.
var ErrNoBackup = errors.New("no previous binary was kept; an update keeps one at <executable>.bak")

// RollbackOptions configures one rollback run.
type RollbackOptions struct {
	Current string
	DryRun  bool
	Force   bool
	// ExePath is the resolved path of the running executable.
	ExePath string
	Confirm func(current, target string) error
}

// BackupPath is where Update keeps the binary it replaced.
func BackupPath(exe string) string { return exe + ".bak" }

// Rollback puts the binary Update kept back in place. The backup is opened once without following
// links and every check runs on that descriptor, so what is vetted is what is copied. The staged
// copy must start and report a version before anything is swapped, so a bad backup changes nothing.
func Rollback(ctx context.Context, o RollbackOptions) (Result, error) {
	backup := BackupPath(o.ExePath)
	res := Result{Current: o.Current, Path: o.ExePath, Backup: backup}
	if runtime.GOOS == "windows" {
		return res, errors.New("in-place rollback is not supported on Windows, re-run install-cli.ps1")
	}
	if hint := ManagedPathHint(o.ExePath); hint != "" && !o.Force {
		return res, fmt.Errorf("%w: %s. Pass --force to replace it anyway", ErrManagedPath, hint)
	}
	in, err := openNoFollow(backup)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return res, ErrNoBackup
	case err != nil:
		return res, fmt.Errorf("refusing %s: it is not a plain file we can open (%w)", backup, err)
	}
	defer func() { _ = in.Close() }()
	if err := vetBackup(in, backup, o.ExePath); err != nil {
		return res, err
	}
	stage, err := stageFile(o.ExePath)
	if err != nil {
		return res, err
	}
	defer func() { _ = os.Remove(stage) }()
	if err := copyReader(stage, in); err != nil {
		return res, err
	}
	prev, err := smokeVersion(ctx, stage, "kept binary")
	if err != nil {
		return res, err
	}
	if prev == "" {
		return res, errors.New("the kept binary did not report a version")
	}
	res.Target = prev
	switch {
	case prev == o.Current:
		res.Action = ActionUpToDate
		return res, nil
	case o.DryRun:
		res.Action = ActionWouldRollback
		return res, nil
	}
	if o.Confirm != nil {
		if err := o.Confirm(o.Current, prev); err != nil {
			return res, err
		}
	}
	prior, _ := hashFile(o.ExePath)
	if err := os.Rename(stage, o.ExePath); err != nil {
		return res, fmt.Errorf("replace %s: %w", o.ExePath, err)
	}
	res.Alias = RefreshAlias(o.ExePath, prior)
	res.Action = ActionRolledBack
	return res, nil
}

// vetBackup checks the open descriptor: a plain file, not writable by group or others, and owned by
// the executable's owner, the current user or root.
func vetBackup(in *os.File, backup, exe string) error {
	st, err := in.Stat()
	if err != nil {
		return fmt.Errorf("read the kept binary: %w", err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("refusing %s: it is not a plain file", backup)
	}
	if st.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("refusing %s: it is writable by group or others", backup)
	}
	exeSt, err := os.Stat(exe)
	if err != nil {
		return fmt.Errorf("read the running executable: %w", err)
	}
	if err := ownerTrusted(st, exeSt); err != nil {
		return fmt.Errorf("refusing %s: %w", backup, err)
	}
	return nil
}

func copyReader(dst string, in io.Reader) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0) //nolint:gosec // dst is our own staged file
	if err != nil {
		return fmt.Errorf("open staged file: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("write staged file: %w", err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return fmt.Errorf("sync staged file: %w", err)
	}
	return out.Close()
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p) //nolint:gosec // our own executable or its backup
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RefreshAlias keeps an existing `lrail` next to exe on the new binary, but only when the file is
// ours: a symlink that resolves to exe or its backup is re-pointed, and a regular file is replaced
// only when its SHA-256 equals priorSHA (the binary just swapped out). Anything else, such as a
// user's wrapper script, is left alone. It never creates one and returns the path it refreshed or "".
func RefreshAlias(exe, priorSHA string) string {
	alias := filepath.Join(filepath.Dir(exe), AliasName)
	if alias == exe {
		return ""
	}
	st, err := os.Lstat(alias)
	if err != nil {
		return ""
	}
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		want := filepath.Base(exe)
		if cur, rerr := os.Readlink(alias); rerr == nil && cur == want {
			return alias
		}
		got, gerr := filepath.EvalSymlinks(alias)
		if gerr != nil || !samePath(got, exe) && !samePath(got, BackupPath(exe)) {
			return ""
		}
		tmp := alias + ".new"
		_ = os.Remove(tmp)
		if os.Symlink(want, tmp) != nil {
			return ""
		}
		if os.Rename(tmp, alias) != nil {
			_ = os.Remove(tmp)
			return ""
		}
		return alias
	case st.Mode().IsRegular():
		if priorSHA == "" {
			return ""
		}
		if sum, herr := hashFile(alias); herr != nil || sum != priorSHA {
			return ""
		}
		stage, serr := stageFile(alias)
		if serr != nil {
			return ""
		}
		if copyInto(stage, exe) != nil || os.Rename(stage, alias) != nil {
			_ = os.Remove(stage)
			return ""
		}
		return alias
	}
	return ""
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}
