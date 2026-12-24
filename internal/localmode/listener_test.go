package localmode

import (
	"context"
	"net"
	"os"
	"testing"
	"time"
)

func TestVerifyDevListener(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	check := func(child int) error {
		if err := WriteState(State{PID: os.Getpid(), ChildPID: child, DataDir: dir, Started: time.Now()}); err != nil {
			t.Fatal(err)
		}
		return VerifyDevListener(context.Background(), dir, port)
	}
	if err := check(os.Getpid()); err != nil {
		t.Fatalf("own listener: %v", err)
	}
	if check(os.Getppid()) == nil {
		t.Error("a listener owned by another process must be refused")
	}
	if check(0) == nil {
		t.Error("a restarting control plane must be refused")
	}
	_ = ln.Close()
	if check(os.Getpid()) == nil {
		t.Error("a port nobody holds must be refused")
	}
}
