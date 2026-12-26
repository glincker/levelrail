package frameworks

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files, links map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range links {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Skipf("symlinks are not available: %v", err)
		}
	}
}

func TestDropEscapingSymlinks(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "checkout")
	writeTree(t, base, map[string]string{"outside.json": "{}", "checkout-sibling/a": "x"}, nil)
	writeTree(t, root, map[string]string{"shared/package.json": "{}", "a/b/c/file": "x"}, map[string]string{
		"app/package.json": "../shared/package.json",
		"abs-inside":       filepath.Join(root, "shared"),
		"dangling":         "not/there/yet",
		"dir":              "a/b/c",
		"up-in-dir":        "dir/../../..",
		"self":             ".",

		"relative":      "../outside.json",
		"absolute":      filepath.Join(base, "outside.json"),
		"sibling":       filepath.Join(base, "checkout-sibling", "a"),
		"deep/device":   strings.Repeat("../", 40) + "dev/zero",
		"through-dir":   "dir/../../../../outside.json",
		"loop":          "loop",
		"dangling-away": "missing/../../outside.json",

		"x/y/up":          "../..",
		"chained":         "x/y/up/../outside.json",
		"nested/.git/out": "../../../outside.json",
	})
	got, err := DropEscapingSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{"absolute", "chained", "dangling-away", "deep/device", "loop", "nested/.git/out", "relative", "sibling", "through-dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dropped %v, want %v", got, want)
	}
	for _, name := range want {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still in the checkout", name)
		}
	}
	if b, err := ReadRepoFile(filepath.Join(root, "app/package.json")); err != nil || string(b) != "{}" {
		t.Errorf("a link inside the checkout must keep working: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(base, "outside.json")); err != nil {
		t.Errorf("the link target must not be touched: %v", err)
	}
}

func TestReadRepoFileRefusesDevicesAndOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "package.json")
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, maxRepoFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRepoFile(big); !errors.Is(err, errRepoFileSize) {
		t.Errorf("oversized file: err = %v", err)
	}
	if _, err := ReadRepoFile(dir); !errors.Is(err, errNotRegularFile) {
		t.Errorf("directory: err = %v", err)
	}
	if _, err := os.Stat("/dev/zero"); err == nil {
		writeTree(t, dir, nil, map[string]string{"next.config.js": "/dev/zero"})
		if _, err := ReadRepoFile(filepath.Join(dir, "next.config.js")); !errors.Is(err, errNotRegularFile) {
			t.Errorf("device: err = %v", err)
		}
	}
}
