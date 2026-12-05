package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLocalWriteTreeExcludesSecretFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.go", ".env", ".env.example", "secrets.txt", "skip.log"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	o := LocalTree{Root: dir, Exclude: []string{"*.log"}, Skip: []string{filepath.Join(dir, "secrets.txt")}}
	if err := writeLocalTree(context.Background(), &buf, o); err != nil {
		t.Fatal(err)
	}
	var names []string
	tr := tar.NewReader(&buf)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "link" && (h.Typeflag != tar.TypeSymlink || h.Size != 0) {
			t.Errorf("link followed: %+v", h)
		}
		names = append(names, h.Name)
	}
	if !slices.Equal(names, []string{".env.example", "link", "main.go"}) {
		t.Fatalf("copied %v", names)
	}
}

func TestLocalSecretReplacer(t *testing.T) {
	r := localSecretReplacer(map[string]string{"A": "hunter22", "B": "line-one\nline-two"})
	if got := r.Replace("hunter22 line-two"); got != "*** ***" {
		t.Fatal(got)
	}
}
