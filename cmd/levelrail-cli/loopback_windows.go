//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/neterr"
)

// loopbackRefused reports whether a failed dial of addr proves nothing is listening.
func loopbackRefused(_ context.Context, network, addr string, err error) bool {
	if noListener(err) {
		return true
	}
	// Windows retries a refused connect for about 2s, so a timeout alone proves nothing.
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		return false
	}
	return exclusivelyBindable(network, addr)
}

func noListener(err error) bool {
	return neterr.Refused(err) || errors.Is(err, windows.WSAEADDRNOTAVAIL) ||
		errors.Is(err, windows.WSAEAFNOSUPPORT) || errors.Is(err, windows.WSAENETUNREACH)
}

// exclusivelyBindable binds the address and its family's wildcard, which Windows lets coexist.
// It never listens, so no firewall prompt appears.
func exclusivelyBindable(network, addr string) bool {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return false
	}
	for _, ip := range []netip.Addr{ap.Addr(), {}} {
		if err := bindExclusive(network, ip, int(ap.Port())); err != nil {
			return noListener(err)
		}
	}
	return true
}

// bindExclusive binds ip, or the wildcard when ip is zero, and closes the socket.
func bindExclusive(network string, ip netip.Addr, port int) error {
	family, sa := windows.AF_INET, windows.Sockaddr(&windows.SockaddrInet4{Port: port})
	if network == "tcp6" {
		s := &windows.SockaddrInet6{Port: port}
		if ip.IsValid() {
			s.Addr = ip.As16()
		}
		family, sa = windows.AF_INET6, s
	} else if ip.IsValid() {
		sa = &windows.SockaddrInet4{Port: port, Addr: ip.As4()}
	}
	fd, err := windows.Socket(family, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		return fmt.Errorf("open socket: %w", err)
	}
	defer func() { _ = windows.Closesocket(fd) }()
	// SO_EXCLUSIVEADDRUSE is defined as the complement of SO_REUSEADDR.
	if err := windows.SetsockoptInt(fd, windows.SOL_SOCKET, ^windows.SO_REUSEADDR, 1); err != nil {
		return fmt.Errorf("set exclusive use: %w", err)
	}
	if err := windows.Bind(fd, sa); err != nil {
		return fmt.Errorf("bind: %w", err)
	}
	return nil
}

func bindDenied(err error) bool { return errors.Is(err, windows.WSAEACCES) }
