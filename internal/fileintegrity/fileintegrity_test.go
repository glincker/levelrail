package fileintegrity

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestBaselineThenCompare(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	kept := write("kept", "a")
	edited := write("edited", "a")
	gone := write("gone", "a")
	roots := []string{dir, filepath.Join(dir, "missing")}
	base, err := Scan(context.Background(), roots, time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(t.TempDir(), "sub", "baseline.json")
	if err := Save(store, base); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(store)
	if err != nil {
		t.Fatal(err)
	}

	write("edited", "b")
	added := write("added", "a")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	now, err := Scan(context.Background(), loaded.Roots, time.Unix(2, 0))
	if err != nil {
		t.Fatal(err)
	}
	r := Compare(loaded, now)
	if r.Clean() || r.Unchanged != 1 {
		t.Fatalf("report = %+v, %s unchanged", r, kept)
	}
	if len(r.Added) != 1 || r.Added[0].Path != added || len(r.Removed) != 1 || r.Removed[0].Path != gone {
		t.Fatalf("added/removed = %+v %+v", r.Added, r.Removed)
	}
	if len(r.Changed) != 1 || r.Changed[0].Path != edited || !slices.Equal(r.Changed[0].What, []string{"content"}) {
		t.Fatalf("changed = %+v", r.Changed)
	}
}

func TestPaths(t *testing.T) {
	got := Paths(func(string) (string, bool) { return " /a/b/ , ,/c", true })
	if !slices.Equal(got, []string{"/a/b", "/c"}) {
		t.Fatalf("got %v", got)
	}
	if got := Paths(func(string) (string, bool) { return "", false }); !slices.Equal(got, DefaultPaths()) {
		t.Fatalf("default = %v", got)
	}
}
