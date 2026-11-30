// Package keyfile writes key material to disk so a crash or power loss
// never leaves a truncated key or a rename that was not persisted.
package keyfile

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// file is the subset of *os.File the write path needs.
type file interface {
	Name() string
	Chmod(os.FileMode) error
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

// fsys is a seam so tests can observe the order of the durable steps.
type fsys interface {
	CreateTemp(dir, pattern string) (file, error)
	Rename(oldpath, newpath string) error
	Remove(name string) error
	SyncDir(dir string) error
}

type osFS struct{}

func (osFS) CreateTemp(dir, pattern string) (file, error) { return os.CreateTemp(dir, pattern) }
func (osFS) Rename(oldpath, newpath string) error         { return os.Rename(oldpath, newpath) }
func (osFS) Remove(name string) error                     { return os.Remove(name) }

func (osFS) SyncDir(dir string) error {
	// Windows cannot open a directory for fsync; NTFS journals the rename itself.
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir) //nolint:gosec // the key file's own directory
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	// Some filesystems cannot fsync a directory; the rename is still atomic there.
	if err := d.Sync(); err != nil && !dirSyncUnsupported(err) {
		return err
	}
	return nil
}

func dirSyncUnsupported(err error) bool {
	return errors.Is(err, os.ErrInvalid) || errors.Is(err, syscall.EINVAL) ||
		errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EPERM)
}

var defaultFS fsys = osFS{}

// Write stores data at path with mode 0600: temp file in the same
// directory, fsync, rename over path, then fsync the directory.
func Write(path string, data []byte) error {
	return write(defaultFS, path, data)
}

func write(fs fsys, path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := fs.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("keyfile: create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = fs.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyfile: chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyfile: write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("keyfile: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("keyfile: close temp file: %w", err)
	}
	if err := fs.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("keyfile: rename into place: %w", err)
	}
	renamed = true
	// The key is already in place, so a failed directory sync is only logged.
	syncDirLogged(fs, dir)
	return nil
}

// Rename moves oldpath over newpath and fsyncs the directory so the swap survives a crash.
func Rename(oldpath, newpath string) error {
	if err := defaultFS.Rename(oldpath, newpath); err != nil {
		return err
	}
	syncDirLogged(defaultFS, filepath.Dir(newpath))
	return nil
}

func syncDirLogged(fs fsys, dir string) {
	if err := fs.SyncDir(dir); err != nil {
		slog.Warn("keyfile: the key file was written but its directory could not be synced", slog.String("dir", dir), slog.String("error", err.Error()))
	}
}
