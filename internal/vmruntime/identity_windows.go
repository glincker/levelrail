//go:build windows

package vmruntime

import (
	"errors"
	"os"
)

func fileIdentity(os.FileInfo) (string, error) {
	// ref: a8eb3c9097be
	return "", errors.New("shared folders are not supported on this platform")
}
