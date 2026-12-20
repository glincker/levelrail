package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveDownload_DestAppearingMidFetchIsNotOverwritten(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out.bin")
	fetch := func(w io.Writer) (int64, error) {
		if err := os.WriteFile(dest, []byte("theirs"), 0o600); err != nil {
			return 0, err
		}
		n, err := w.Write([]byte("ours"))
		return int64(n), err
	}
	if _, err := saveDownload(dest, false, fetch); err == nil {
		t.Fatal("want an error when the file appeared during the download")
	}
	if b := readTestFile(t, dest); string(b) != "theirs" {
		t.Fatalf("dest = %q, want the existing file kept", b)
	}
	if _, err := saveDownload(dest, true, fetch); err != nil {
		t.Fatalf("--force: %v", err)
	}
	if b := readTestFile(t, dest); string(b) != "ours" {
		t.Fatalf("forced dest = %q", b)
	}
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".download-*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // path is under t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	return b
}
