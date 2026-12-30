package leftovers

import (
	"os"
	"path/filepath"
	"testing"
)

const (
	ours    = "https://images.example/ours.img"
	foreign = "https://images.example/theirs.img"
	shared  = "https://images.example/shared.img"
)

func cacheImage(t *testing.T, root, address string) string {
	t.Helper()
	dir := imageCacheDir(root, address)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data"), []byte("img"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestImagesListsOnlyWhatThisInstallDownloaded(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	cacheImage(t, root, shared) // there before us
	cacheImage(t, root, foreign)
	template := []byte("images:\n- location: " + ours + "\n- location: " + shared + "\n- location: /local/file.img\n")
	if err := ClaimImages(data, root, template); err != nil {
		t.Fatal(err)
	}
	if got := Images(data, root); len(got) != 0 {
		t.Fatalf("nothing of ours is cached yet: %v", got)
	}
	dir := cacheImage(t, root, ours)
	got := Images(data, root)
	if len(got) != 1 || got[0].Path != dir {
		t.Fatalf("got %v", got)
	}

	other := t.TempDir()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	if got := Images(data, root); len(got) != 0 {
		t.Fatalf("a link was followed: %v", got)
	}
}

func TestAClaimEndsWithItsCacheFolder(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	if err := ClaimImages(data, root, []byte("images:\n- location: "+ours+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := ReleaseMissing(data, root); err != nil {
		t.Fatal(err)
	}
	cacheImage(t, root, ours) // someone else downloads it later
	if got := Images(data, root); len(got) != 0 {
		t.Fatalf("a released claim was listed: %v", got)
	}
}
