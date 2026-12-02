package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFreeSpaceGuardSkipsAndRecords(t *testing.T) {
	root := t.TempDir()
	r := Routed{LocalRoot: root}
	d := Destination{Endpoint: LocalEndpointScheme, Bucket: "b"}
	oldFree := diskFreeFunc
	t.Cleanup(func() { diskFreeFunc = oldFree; localMinFreeMB.Store(nil) })
	SetLocalMinFreeSource(func() int { return 512 })

	diskFreeFunc = func(string) (int64, error) { return 100 << 20, nil }
	err := r.Upload(context.Background(), d, "x.dump", strings.NewReader("data"), 4)
	if err == nil || !strings.Contains(err.Error(), "skipped") {
		t.Fatalf("want skip error, got %v", err)
	}
	if _, serr := os.Stat(filepath.Join(root, "b", "x.dump")); serr == nil {
		t.Fatal("backup written despite low disk")
	}
	if LastLocalStatus().LastSkip == "" {
		t.Fatal("skip not recorded")
	}

	diskFreeFunc = func(string) (int64, error) { return 5 << 30, nil }
	if err := r.Upload(context.Background(), d, "x.dump", strings.NewReader("data"), 4); err != nil {
		t.Fatalf("upload with space: %v", err)
	}
	if LastLocalStatus().LastSkip != "" {
		t.Fatal("skip not cleared after a good write")
	}
}

func TestLocalDeleteStaysInsideRootAndNeverFollowsSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(victim, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := Routed{LocalRoot: root}
	d := Destination{Endpoint: LocalEndpointScheme, Bucket: "b"}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "b", "link")); err != nil {
		t.Skip("symlinks unavailable")
	}

	for _, key := range []string{"../../escape", "link/keep.txt"} {
		if err := r.Delete(context.Background(), d, key); err == nil {
			t.Fatalf("delete %q should be refused", key)
		}
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("file outside the root was touched: %v", err)
	}
	// A symlink object pointing out of the root is refused, so its target is never reached.
	if err := os.Symlink(victim, filepath.Join(root, "b", "old.dump")); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(context.Background(), d, "old.dump"); err == nil {
		t.Fatal("delete through a symlink out of the root should be refused")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("symlink target was deleted: %v", err)
	}
}
