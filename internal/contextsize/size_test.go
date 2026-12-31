package contextsize

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMeasure(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string, size int) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("node_modules/dep/blob", 4<<20)
	write("main.go", 10)
	write("logs/huge.log", 8<<20)
	write("logs/keep.txt", 5)
	if err := os.WriteFile(filepath.Join(dir, ".dockerignore"), []byte("logs\n!logs/keep.txt\n.dockerignore\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := Measure(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 3 || got.Bytes != 4<<20+15 {
		t.Errorf("report = %+v, want ignored paths left out", got)
	}
	if len(got.Top) == 0 || got.Top[0].Name != "node_modules" || !got.Top[0].Dir {
		t.Fatalf("top = %+v, want node_modules first", got.Top)
	}
	lines := got.Lines(1 << 20)
	if len(lines) != 2 || !strings.Contains(lines[0], "node_modules/ (4.0 MB)") || !strings.HasPrefix(lines[1], "build context is over 1.0 MB") {
		t.Errorf("lines = %q", lines)
	}
	if n := len(got.Lines(0)); n != 1 {
		t.Errorf("threshold 0 gives %d lines, want 1", n)
	}
}
