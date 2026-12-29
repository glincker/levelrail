package sourcecache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneKeepsMirrorOpenedDuringDelete(t *testing.T) {
	now := time.Now()
	base := t.TempDir()
	c := New(Config{Dir: base, MaxBytes: 1000, MaxAge: time.Hour}, nil)
	const repo = "https://example.com/a/b.git"
	key := mirrorKey(repo, "")
	seedMirror(t, base, key, 10, now.Add(-2*time.Hour))

	var fresh string
	c.removeDir = func(trash string) error {
		dir, release, err := c.acquire(repo, "")
		if err != nil {
			return err
		}
		t.Cleanup(release)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		fresh = filepath.Join(dir, "pack")
		if err := os.WriteFile(fresh, []byte("x"), 0o600); err != nil {
			return err
		}
		return os.RemoveAll(trash)
	}
	removed, err := c.Prune(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed %v, want one mirror", removed)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("mirror opened during the delete was lost: %v", err)
	}
}
