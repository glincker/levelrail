//go:build windows

package cliupdate

import (
	"errors"
	"os"
)

func openNoFollow(string) (*os.File, error) {
	return nil, errors.New("in-place rollback is not supported on Windows")
}

func ownerTrusted(_, _ os.FileInfo) error {
	return errors.New("in-place rollback is not supported on Windows")
}
