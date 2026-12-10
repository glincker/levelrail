//go:build darwin

package core

import "golang.org/x/sys/unix"

func peerUID(fd int) (uint32, error) {
	// ref: 67afa001394b
	cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return 0, err
	}
	return cred.Uid, nil
}
