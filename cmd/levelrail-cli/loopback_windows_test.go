//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/neterr"
)

// The holder binds without listening, so a wildcard case raises no firewall prompt.
func TestDialTimeoutAloneIsNotFree(t *testing.T) {
	timeout := &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}
	for _, c := range []struct {
		name, network, host string
		ip                  netip.Addr
	}{
		{"v4", "tcp4", "127.0.0.1", netip.MustParseAddr("127.0.0.1")},
		{"v4 wildcard", "tcp4", "127.0.0.1", netip.Addr{}},
		{"v6", "tcp6", "::1", netip.IPv6Loopback()},
		{"v6 wildcard", "tcp6", "::1", netip.Addr{}},
	} {
		fd, port, err := holdPort(c.network, c.ip)
		if err != nil {
			t.Logf("%s: not available: %v", c.name, err)
			continue
		}
		addr := net.JoinHostPort(c.host, strconv.Itoa(port))
		if loopbackRefused(context.Background(), c.network, addr, timeout) {
			t.Errorf("%s: a held port read as free after a dial timeout", c.name)
		}
		_ = windows.Closesocket(fd)
		if !loopbackRefused(context.Background(), c.network, addr, timeout) {
			t.Errorf("%s: a closed port must read as free", c.name)
		}
	}
}

// holdPort binds an ephemeral port on ip, or on the wildcard when ip is zero.
func holdPort(network string, ip netip.Addr) (windows.Handle, int, error) {
	family, sa := windows.AF_INET, windows.Sockaddr(&windows.SockaddrInet4{})
	if network == "tcp6" {
		s := &windows.SockaddrInet6{}
		if ip.IsValid() {
			s.Addr = ip.As16()
		}
		family, sa = windows.AF_INET6, s
	} else if ip.IsValid() {
		sa = &windows.SockaddrInet4{Addr: ip.As4()}
	}
	fd, err := windows.Socket(family, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		return 0, 0, fmt.Errorf("open socket: %w", err)
	}
	if err := windows.Bind(fd, sa); err != nil {
		_ = windows.Closesocket(fd)
		return 0, 0, fmt.Errorf("bind: %w", err)
	}
	bound, err := windows.Getsockname(fd)
	if err != nil {
		_ = windows.Closesocket(fd)
		return 0, 0, fmt.Errorf("read port: %w", err)
	}
	switch a := bound.(type) {
	case *windows.SockaddrInet4:
		return fd, a.Port, nil
	case *windows.SockaddrInet6:
		return fd, a.Port, nil
	}
	_ = windows.Closesocket(fd)
	return 0, 0, errors.New("unknown address family")
}

func TestOccupiedBindErrorIsRecognised(t *testing.T) {
	for _, c := range []struct{ network, addr string }{{"tcp4", "127.0.0.1:0"}, {"tcp6", "[::1]:0"}} {
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), c.network, c.addr)
		if err != nil {
			t.Logf("no %s here: %v", c.network, err)
			continue
		}
		second, err := (&net.ListenConfig{}).Listen(context.Background(), c.network, ln.Addr().String())
		if err == nil {
			_ = second.Close()
			t.Errorf("%s: bound an occupied port", c.network)
		} else if !neterr.AddrInUse(err) && !bindDenied(err) {
			t.Errorf("%s: occupied port not recognised: %v", c.network, err)
		}
		_ = ln.Close()
	}
}
