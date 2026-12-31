package main

import (
	"errors"
	"syscall"
	"testing"
)

func TestLANHint(t *testing.T) {
	gone := error(syscall.EHOSTUNREACH)
	if lanHint(gone, "192.168.1.5", "darwin", 15, "vscode") == "" || lanHint(gone, "nas.local", "darwin", 26, "") == "" {
		t.Fatal("expected a hint")
	}
	for name, got := range map[string]string{
		"public": lanHint(gone, "8.8.8.8", "darwin", 15, ""),
		"other":  lanHint(errors.New("connection refused"), "192.168.1.5", "darwin", 15, ""),
		"older":  lanHint(gone, "192.168.1.5", "darwin", 14, ""),
		"linux":  lanHint(gone, "192.168.1.5", "linux", 15, ""),
	} {
		if got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}
