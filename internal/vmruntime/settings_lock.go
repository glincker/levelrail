package vmruntime

import (
	"errors"
	"os"
	"path/filepath"
)

// LockPath is the lock file that orders writers of the settings file at path.
func LockPath(path string) string { return path + ".lock" }

// Update changes the stored settings while holding the writer lock, so concurrent commands cannot
// undo each other. Nothing is saved when apply fails.
func Update(path string, apply func(*Settings) error) error {
	// ref: 19bae8f0ee67
	return locked(path, func() error {
		s, err := Load(path)
		if err != nil {
			return err
		}
		if err := apply(&s); err != nil {
			return err
		}
		return Save(path, s)
	})
}

// Upsert is Update for first writes: fresh is saved as it is when no file exists yet.
func Upsert(path string, fresh Settings, apply func(*Settings)) error {
	return locked(path, func() error {
		s, err := Load(path)
		switch {
		case errors.Is(err, ErrNotFound):
			s = fresh
		case err != nil:
			return err
		default:
			apply(&s)
		}
		return Save(path, s)
	})
}

func locked(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(LockPath(path), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // beside the per-user settings file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := LockFile(f); err != nil {
		return err
	}
	return fn()
}
