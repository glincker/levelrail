//go:build !windows

package core

import (
	"errors"
	"fmt"
	"net"
)

var errPeerMismatch = errors.New("engine socket peer is not the expected user")

// checkPeer refuses a unix connection whose peer uid differs from want.
func checkPeer(conn net.Conn, want uint32) error {
	// ref: 24227cac4826
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return fmt.Errorf("%w: not a unix connection", errPeerMismatch)
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	var uid uint32
	var perr error
	if err := raw.Control(func(fd uintptr) { uid, perr = peerUID(int(fd)) }); err != nil {
		return err
	}
	if perr != nil {
		return fmt.Errorf("%w: %w", errPeerMismatch, perr)
	}
	if uid != want {
		return errPeerMismatch
	}
	return nil
}
