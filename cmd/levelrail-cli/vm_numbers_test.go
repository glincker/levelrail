package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestVMReclaimSaysWhatTheDiskTakes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no block counts")
	}
	e, _ := runningVM(t)
	if err := os.MkdirAll(e.instanceDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.instanceDir(), vmDiskImage), bytes.Repeat([]byte("x"), 1<<16), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := e.reclaim(context.Background(), false, false, &out); err != nil || !strings.Contains(out.String(), "The VM disk took") {
		t.Fatalf("%v %q", err, out.String())
	}
}

func TestSpeedWritesEveryFile(t *testing.T) {
	dir := t.TempDir()
	if err := writeSmallFiles(context.Background(), dir, 5); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadDir(dir)
	if err != nil || len(got) != 5 {
		t.Fatalf("%d %v", len(got), err)
	}
}
