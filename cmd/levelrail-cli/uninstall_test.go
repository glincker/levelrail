package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUninstallAsksPerGroupAndNeverFollowsLinks(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	keep := filepath.Join(outside, "keep")
	link, data := filepath.Join(home, "link"), filepath.Join(home, "data")
	if err := errors.Join(os.WriteFile(keep, []byte("x"), 0o600), os.Symlink(outside, link), os.MkdirAll(data, 0o700)); err != nil {
		t.Fatal(err)
	}
	group := func(name string, isData bool, path string) removalGroup {
		return removalGroup{Name: name, Data: isData, Paths: []string{path},
			remove: func(context.Context) error { return removeOwned([]string{path}) }}
	}
	h := uninstallHost{groups: []removalGroup{group("link", false, link), group("data", true, data), {Name: "tool", Note: "use brew"}}}

	var out bytes.Buffer
	if err := h.run(context.Background(), &out); err == nil {
		t.Fatal("removed without a terminal")
	}
	// A plain yes is not enough for data.
	h.input = strings.NewReader("yes\nyes\n")
	if err := h.run(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link kept: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("link target removed: %v", err)
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatalf("data removed on a plain yes: %v", err)
	}
	if !strings.Contains(out.String(), "use brew") {
		t.Fatalf("out = %q", out.String())
	}
}
