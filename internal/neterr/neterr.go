// Package neterr recognises common socket failures on every OS. On Windows a socket returns
// a WSA code, which the syscall package's ECONNREFUSED and its siblings do not match.
package neterr

import (
	"errors"
	"syscall"
)

// Refused reports whether nothing was listening at the dialed address.
func Refused(err error) bool { return is(err, syscall.ECONNREFUSED, connRefused) }

// Reset reports whether the peer or a proxy dropped the connection.
func Reset(err error) bool { return is(err, syscall.ECONNRESET, connReset) }

// AddrInUse reports whether another socket already holds the address.
func AddrInUse(err error) bool { return is(err, syscall.EADDRINUSE, addrInUse) }

func is(err error, portable, native syscall.Errno) bool {
	return errors.Is(err, portable) || errors.Is(err, native)
}
