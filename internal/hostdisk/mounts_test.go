//go:build unix

package hostdisk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFoldersNeverEntersNetworkMounts(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir()) // mountinfo lists real paths, macOS temp dirs are links
	if err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(root, "dead share")
	if err := os.MkdirAll(filepath.Join(dead, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	info := "36 35 98:0 / " + filepath.ToSlash(root) + " rw - ext4 /dev/sda1 rw\n" +
		"37 36 0:40 / " + filepath.ToSlash(root) + `/dead\040share rw shared:1 - nfs4 host:/x rw` + "\n"
	mounts := parseMounts(info)
	lim := FolderLimitsFromEnv()

	res, err := folders(context.Background(), root, lim, mounts)
	if err != nil || res.OtherFilesystems != 1 || len(res.Folders) != 0 {
		t.Fatalf("walk = %+v %v", res, err)
	}
	if _, err := folders(context.Background(), filepath.Join(dead, "inside"), lim, mounts); !errors.Is(err, ErrNetworkFS) {
		t.Fatalf("root under network mount = %v", err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink("dead share", link); err != nil {
		t.Fatal(err)
	}
	if _, err := folders(context.Background(), filepath.Join(link, "inside"), lim, mounts); !errors.Is(err, ErrNetworkFS) {
		t.Fatalf("root behind a link into a network mount = %v", err)
	}
}
