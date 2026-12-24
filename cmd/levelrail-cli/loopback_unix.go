//go:build !windows

package main

import (
	"context"
	"errors"
	"syscall"

	"github.com/glincker/levelrail/internal/neterr"
)

// loopbackRefused reports whether a failed dial of addr proves nothing is listening.
func loopbackRefused(_ context.Context, _, _ string, err error) bool {
	// A host without IPv6 loopback cannot have a listener there either.
	return neterr.Refused(err) || errors.Is(err, syscall.EADDRNOTAVAIL) ||
		errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.ENETUNREACH)
}

func bindDenied(err error) bool { return errors.Is(err, syscall.EACCES) }
