package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A direct read can put a question in front of output the pager still holds.
func TestPromptsReadThroughTheSharedHelpers(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	for _, f := range files {
		if f == "confirm.go" || strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // this package's own source
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{`ReadString('\n')`, "term.ReadPassword("} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s reads with %s; use typedLine, readTyped or readHidden", f, bad)
			}
		}
	}
}

func TestHeldOutputAppearsAfterAPause(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	p := &lazyPager{dst: f, argv: []string{"cat"}, maxRows: 100, hold: 10 * time.Millisecond}
	t.Cleanup(p.finish)
	_, _ = p.Write([]byte("working\n"))
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := os.ReadFile(f.Name())
		if string(got) == "working\n" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still held: %q", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
