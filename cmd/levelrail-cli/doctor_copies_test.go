package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLICopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix executables and links")
	}
	a, b := t.TempDir(), t.TempDir()
	name := cliNames()[0] // the long name, so the short link below is its alias
	for _, p := range []string{filepath.Join(a, name), filepath.Join(b, name)} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // a fake executable
			t.Fatal(err)
		}
	}
	// The short name linking to the first copy is not a second copy.
	if err := os.Symlink(filepath.Join(a, name), filepath.Join(a, "lrail")); err != nil {
		t.Fatal(err)
	}
	path := strings.Join([]string{a, b, a, "relative"}, string(os.PathListSeparator))
	copies := cliCopies(path)
	if len(copies) != 2 || copies[0].Path != filepath.Join(a, name) {
		t.Fatalf("copies = %+v", copies)
	}
	msg, fix := describeCopies(copies)
	if !strings.Contains(msg, "2 copies") || !strings.Contains(fix, "rm '"+filepath.Join(b, name)+"'") {
		t.Fatalf("msg %q fix %q", msg, fix)
	}
	if _, ok := localCopiesCheck(vmEnvMap(map[string]string{"PATH": a})); ok {
		t.Fatal("one copy reported")
	}
}
