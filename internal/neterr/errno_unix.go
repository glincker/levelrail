//go:build !windows

package neterr

import "syscall"

const (
	connRefused = syscall.ECONNREFUSED
	connReset   = syscall.ECONNRESET
	addrInUse   = syscall.EADDRINUSE
)
