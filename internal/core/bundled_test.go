package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBundledPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "levelrail")
	if got := BundledPath(exe); got != "" {
		t.Fatalf("absent engine should give empty path, got %q", got)
	}
	if got := BundledPath(""); got != "" {
		t.Fatalf("empty exe should give empty path, got %q", got)
	}
	name := BundledName
	if filepath.Ext(exe) == "" && os.PathSeparator == '\\' {
		name += ".exe"
	}
	want := filepath.Join(dir, name)
	if err := os.WriteFile(want, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := BundledPath(exe); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
