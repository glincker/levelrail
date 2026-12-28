package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTreeWatcherCollapsesSaves(t *testing.T) {
	seq := []string{"a", "b", "c", "c", "c"}
	i := 0
	w := treeWatcher{
		fingerprint: func(context.Context) (string, error) { v := seq[min(i, len(seq)-1)]; i++; return v, nil },
		sleep:       func(context.Context, time.Duration) error { return nil },
		poll:        time.Second,
		debounce:    2 * time.Second,
		warn:        io.Discard,
	}
	got, err := w.next(context.Background(), "a")
	if err != nil || got != "c" {
		t.Fatalf("next = %q, %v, want c", got, err)
	}
}

func TestTreeFingerprintSkipsIgnoredFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sum := func() string {
		t.Helper()
		got, err := treeFingerprint(context.Background(), dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write(".gitignore", "*.log\n")
	write("main.go", "package main")
	before := sum()
	write("debug.log", "noise")
	if sum() != before {
		t.Fatal("an ignored file changed the fingerprint")
	}
	write("main.go", "package main // changed")
	if sum() == before {
		t.Fatal("a source change kept the fingerprint")
	}
}
