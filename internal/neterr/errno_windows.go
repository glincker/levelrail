//go:build windows

package neterr

import "golang.org/x/sys/windows"

const (
	connRefused = windows.WSAECONNREFUSED
	connReset   = windows.WSAECONNRESET
	addrInUse   = windows.WSAEADDRINUSE
)
