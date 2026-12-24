package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/glincker/levelrail/internal/fsacl"
)

// openSecretFile is os.OpenFile for a file that holds secrets. A 0600 mode does not restrict
// other users on Windows, so it also sets the ACL, before old content is dropped or new content written.
func openSecretFile(path string, flags int) (*os.File, error) {
	f, err := os.OpenFile(path, flags&^os.O_TRUNC, 0o600) //nolint:gosec // the operator names the file
	if err != nil {
		return nil, err
	}
	err = protectSecretFile(f)
	if err == nil && flags&os.O_TRUNC != 0 {
		err = truncateRegular(f)
	}
	if err != nil {
		err = errors.Join(err, f.Close())
		// Only an exclusive create proves the file is ours to remove.
		if flags&os.O_EXCL != 0 {
			err = errors.Join(err, os.Remove(path))
		}
		return nil, err
	}
	return f, nil
}

func isRegular(f *os.File) (bool, error) {
	info, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("inspect %s: %w", f.Name(), err)
	}
	return info.Mode().IsRegular(), nil
}

// truncateRegular matches O_TRUNC, which devices and pipes ignore.
func truncateRegular(f *os.File) error {
	if ok, err := isRegular(f); err != nil || !ok {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return fmt.Errorf("empty %s: %w", f.Name(), err)
	}
	return nil
}

// protectSecretFile leaves devices and pipes alone: they have no ACL to set.
func protectSecretFile(f *os.File) error {
	if ok, err := isRegular(f); err != nil || !ok {
		return err
	}
	return fsacl.ProtectLocal(f.Name())
}

// writeSecretFile is os.WriteFile for a file that holds secrets.
func writeSecretFile(path string, data []byte) error {
	f, err := openSecretFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}
