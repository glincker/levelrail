// Package lastlog keeps the last server log lines on the Mac, for reading while the VM is down.
package lastlog

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const fileName = "last-server.log"

// Path is the copy inside the data folder.
func Path(dataDir string) string { return filepath.Join(dataDir, fileName) }

// Save keeps the newest maxBytes of log, whole lines only, mode 0600. An empty log keeps the old copy.
func Save(dataDir string, log []byte, maxBytes int) error {
	// ref: 1c552d8cd54f
	if len(bytes.TrimSpace(log)) == 0 || maxBytes <= 0 {
		return nil
	}
	if len(log) > maxBytes {
		log = log[len(log)-maxBytes:]
		if _, rest, ok := bytes.Cut(log, []byte("\n")); ok {
			log = rest
		}
	}
	tmp, err := os.CreateTemp(dataDir, fileName+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(log)
	if err := errors.Join(tmp.Chmod(0o600), werr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), Path(dataDir))
}

// Read returns the copy and when it was taken. ok is false when there is none.
func Read(dataDir string) (log []byte, at time.Time, ok bool, err error) {
	fi, err := os.Lstat(Path(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, at, false, nil
	}
	if err != nil || !fi.Mode().IsRegular() {
		return nil, at, false, err
	}
	log, err = os.ReadFile(Path(dataDir))
	return log, fi.ModTime(), err == nil, err
}

// Remove deletes the copy.
func Remove(dataDir string) error {
	if err := os.Remove(Path(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
