//go:build linux

package core

import "golang.org/x/sys/unix"

func peerUID(fd int) (uint32, error) {
	// ref: 7d4ba2701410
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return cred.Uid, nil
}
