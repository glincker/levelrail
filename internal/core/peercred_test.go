//go:build linux || darwin

package core

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckPeerUID(t *testing.T) {
	dir, err := os.MkdirTemp("", "lrp")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		if c, err := ln.Accept(); err == nil {
			defer func() { _ = c.Close() }()
			buf := make([]byte, 1)
			_, _ = c.Read(buf)
		}
	}()
	c, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	uid := uint32(os.Geteuid()) //nolint:gosec // uid fits uint32
	if err := checkPeer(c, uid); err != nil {
		t.Fatalf("same uid refused: %v", err)
	}
	if err := checkPeer(c, uid+1); err == nil {
		t.Fatal("different uid accepted")
	}
}
