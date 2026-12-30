package lastlog

import (
	"os"
	"testing"
)

func TestSaveReadRemove(t *testing.T) {
	dir := t.TempDir()
	if _, _, ok, err := Read(dir); ok || err != nil {
		t.Fatalf("no copy: %v %v", ok, err)
	}
	if err := Save(dir, []byte("first line\nsecond\nthird\n"), 12); err != nil {
		t.Fatal(err)
	}
	got, at, ok, err := Read(dir)
	if err != nil || !ok || at.IsZero() || string(got) != "third\n" {
		t.Fatalf("got %q %v %v", got, ok, err)
	}
	if fi, _ := os.Stat(Path(dir)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := Read(dir); ok {
		t.Fatal("still there")
	}
}
