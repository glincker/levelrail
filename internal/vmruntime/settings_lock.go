package vmruntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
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

// Operation is the lifecycle command that holds the VM.
type Operation struct {
	Name  string `json:"name"`
	PID   int    `json:"pid"`
	Since string `json:"since"`
}

// BusyError means another lifecycle command is still running.
type BusyError struct{ Op Operation }

func (e *BusyError) Error() string {
	return fmt.Sprintf("another operation on this VM is already in progress (%s, since %s)", e.Op.Name, e.Op.Since)
}

// LifecyclePath is the lock file that lets one lifecycle command at a time touch the VM.
func LifecyclePath(dataDir string) string { return filepath.Join(dataDir, "lifecycle.lock") }

// A status probe holds the lock for an instant, so taking it is retried before giving up.
const (
	lifecycleTries = 5
	lifecycleWait  = 40 * time.Millisecond
	unknownOp      = "unknown"
	opSuffix       = ".op"
)

// BeginOperation takes the lifecycle lock for name, or returns a *BusyError without waiting for the
// holder. The returned func releases it; a dead process releases it by itself.
func BeginOperation(path, name string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // our data dir
	if err != nil {
		return nil, err
	}
	for i := 1; !TryLockFile(f); i++ {
		if i >= lifecycleTries {
			op := readOperation(path)
			_ = f.Close()
			return nil, &BusyError{Op: op}
		}
		time.Sleep(lifecycleWait)
	}
	raw, err := json.Marshal(Operation{Name: name, PID: os.Getpid(), Since: time.Now().UTC().Format(time.RFC3339)})
	if err == nil {
		err = errors.Join(f.Truncate(0), writeAtStart(f, raw))
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	// Windows locks block reads of the lock file itself, so waiters read this copy.
	_ = os.WriteFile(path+opSuffix, raw, 0o600)
	return func() {
		_ = os.Remove(path + opSuffix)
		_ = f.Truncate(0)
		_ = f.Close()
	}, nil
}

// CurrentOperation reports the lifecycle command in progress, if a live process holds the lock.
func CurrentOperation(path string) (Operation, bool) {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // our data dir
	if err != nil {
		return Operation{}, false
	}
	defer func() { _ = f.Close() }()
	if TryLockFile(f) {
		return Operation{}, false
	}
	return readOperation(path), true
}

func writeAtStart(f *os.File, raw []byte) error {
	_, err := f.WriteAt(raw, 0)
	return err
}

func readOperation(path string) Operation {
	var op Operation
	raw, err := os.ReadFile(path + opSuffix) //nolint:gosec // our data dir
	if err != nil {
		// A holder from an older version writes only the lock file.
		raw, err = os.ReadFile(path) //nolint:gosec // our data dir
	}
	if err != nil || json.Unmarshal(raw, &op) != nil || op.Name == "" {
		op.Name = unknownOp
	}
	return op
}
