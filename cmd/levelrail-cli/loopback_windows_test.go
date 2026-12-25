//go:build windows

package main

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/glincker/levelrail/internal/localmode"
)

// Winsock errnos differ from syscall's, which made every port read as taken.
func TestHostPortStateTellsFreeFromHeld(t *testing.T) {
	ctx := context.Background()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if got := hostPortState(ctx, port); got != localmode.PortInUse {
		t.Errorf("held port: got %s", got)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if got := hostPortState(ctx, port); got != localmode.PortFreeState {
		t.Errorf("released port: got %s", got)
	}
	if !processAlive(os.Getpid()) {
		t.Error("own process reads as not running")
	}
}
