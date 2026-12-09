//go:build !windows && !linux && !darwin

package core

import "errors"

func peerUID(int) (uint32, error) {
	// ref: 7bde8a961d73
	return 0, errors.New("peer credentials unsupported on this platform")
}
