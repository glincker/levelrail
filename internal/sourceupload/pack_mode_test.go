package sourceupload

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A script or program must stay executable even when packed on Windows, which keeps no such bit.
func TestWriteArchiveKeepsProgramsExecutable(t *testing.T) {
	dir := t.TempDir()
	want := map[string]int64{"start.sh": 0o755, "server": 0o755, "notes.txt": 0o644, "empty": 0o644}
	for name, body := range map[string]string{"start.sh": "#!/bin/sh\n", "server": "\x7fELF\x02", "notes.txt": "hi", "empty": ""} {
		mode := os.FileMode(want[name]) //nolint:gosec // small constants above
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := Scan(context.Background(), dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := plan.WriteArchive(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tr, seen := tar.NewReader(gz), 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen++
		if h.Mode != want[h.Name] {
			t.Errorf("%s mode = %o, want %o", h.Name, h.Mode, want[h.Name])
		}
	}
	if seen != len(want) {
		t.Errorf("packed %d files, want %d", seen, len(want))
	}
}
