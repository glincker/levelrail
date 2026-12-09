//go:build !windows

package core

import (
	"strings"
	"testing"
)

func TestSocketPathLongDir(t *testing.T) {
	p, cleanup, err := socketPath("/" + strings.Repeat("d", 150))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if len(p) > maxSockPath {
		t.Fatalf("socket path too long: %d", len(p))
	}
}
