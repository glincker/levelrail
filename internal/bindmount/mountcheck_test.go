package bindmount

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleMountInfo = `22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw
30 22 8:17 / /mnt/disk rw - ext4 /dev/sdb1 rw
31 30 8:33 / /mnt/disk/nested rw - ext4 /dev/sdc1 rw
32 22 8:49 / /mnt/my\040disk rw - ext4 /dev/sdd1 rw
33 22 0:30 / /srv/tab\011dir rw - ext4 /dev/sde1 rw
bad line
`

type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

func lstatDir(string) (fs.FileInfo, error)  { return fakeInfo{fs.ModeDir}, nil }
func lstatLink(string) (fs.FileInfo, error) { return fakeInfo{fs.ModeSymlink}, nil }
func lstatMissing(string) (fs.FileInfo, error) {
	return nil, os.ErrNotExist
}

func TestMountPointsDecodesEscapes(t *testing.T) {
	got := MountPoints(strings.NewReader(sampleMountInfo))
	want := []string{"/", "/mnt/disk", "/mnt/disk/nested", "/mnt/my disk", "/srv/tab\tdir"}
	if len(got) != len(want) {
		t.Fatalf("got %q want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("mount %d = %q want %q", i, got[i], want[i])
		}
	}
}

func TestCheckMounted(t *testing.T) {
	mounts := MountPoints(strings.NewReader(sampleMountInfo))
	cases := []struct {
		name    string
		path    string
		lstat   func(string) (fs.FileInfo, error)
		wantErr bool
	}{
		{"mount point itself", "/mnt/disk", lstatDir, false},
		{"below a mount", "/mnt/disk/data", lstatDir, false},
		{"trailing slash", "/mnt/disk/", lstatDir, false},
		{"nested mount", "/mnt/disk/nested/x", lstatDir, false},
		{"space in mount point", "/mnt/my disk/data", lstatDir, false},
		{"tab in mount point", "/srv/tab\tdir", lstatDir, false},
		{"root filesystem", "/srv/data", lstatDir, true},
		{"prefix is not a parent", "/mnt/diskette", lstatDir, true},
		{"symlink", "/mnt/disk/link", lstatLink, true},
		{"missing path", "/mnt/disk/gone", lstatMissing, true},
		{"traversal cleaned onto root fs", "/mnt/disk/../data", lstatDir, true},
		{"relative path", "mnt/disk", lstatDir, true},
		{"forbidden path", "/etc", lstatDir, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkMounted(tc.path, mounts, "", tc.lstat)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestCheckMountedErrorNamesOnlyTheGivenPath(t *testing.T) {
	err := checkMounted("/srv/data", MountPoints(strings.NewReader(sampleMountInfo)), "", lstatDir)
	if !errors.Is(err, ErrNotMounted) {
		t.Fatalf("err = %v, want ErrNotMounted", err)
	}
	if strings.Contains(err.Error(), "/mnt/") {
		t.Fatalf("error leaks another host path: %v", err)
	}
	if !strings.Contains(err.Error(), "path /srv/data is not a mounted disk, mount it or turn off require_mount") {
		t.Fatalf("unexpected text: %v", err)
	}
}

func fakeNS(links map[string]string, files map[string]string) nsReader {
	return nsReader{
		readlink: func(p string) (string, error) {
			if v, ok := links[p]; ok {
				return v, nil
			}
			return "", os.ErrPermission
		},
		open: func(p string) (io.ReadCloser, error) {
			if v, ok := files[p]; ok {
				return io.NopCloser(strings.NewReader(v)), nil
			}
			return nil, os.ErrPermission
		},
	}
}

func TestHostViewNamespaces(t *testing.T) {
	selfTable := "22 1 8:1 / / rw - ext4 /dev/sda1 rw\n"
	hostTable := sampleMountInfo
	files := map[string]string{selfMountInfo: selfTable, hostMountInfo: hostTable}
	cases := []struct {
		name       string
		links      map[string]string
		files      map[string]string
		wantPrefix string
		wantMounts int
		wantErr    bool
	}{
		{"same namespace reads the plain table", map[string]string{selfMountNS: "mnt:[1]", hostMountNS: "mnt:[1]"}, files, "", 1, false},
		{"other namespace reads the host table and root", map[string]string{selfMountNS: "mnt:[2]", hostMountNS: "mnt:[1]"}, files, hostRoot, 5, false},
		{"unknown namespace is treated as other", nil, files, hostRoot, 5, false},
		{"host table unreadable fails closed", map[string]string{selfMountNS: "mnt:[2]", hostMountNS: "mnt:[1]"}, map[string]string{selfMountInfo: selfTable}, "", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mounts, prefix, err := hostView(fakeNS(tc.links, tc.files), "/mnt/disk")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if !errors.Is(err, ErrNotMounted) || !strings.Contains(err.Error(), "/mnt/disk") {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if prefix != tc.wantPrefix || len(mounts) != tc.wantMounts {
				t.Fatalf("prefix %q mounts %d, want %q %d", prefix, len(mounts), tc.wantPrefix, tc.wantMounts)
			}
		})
	}
}

func TestCheckMountedUsesHostRootPrefix(t *testing.T) {
	var seen []string
	lstat := func(p string) (fs.FileInfo, error) {
		seen = append(seen, p)
		return fakeInfo{fs.ModeDir}, nil
	}
	if err := checkMounted("/home/u/media", []string{"/", "/home/u/media"}, hostRoot, lstat); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 || !strings.HasPrefix(seen[0], hostRoot+"/") {
		t.Fatalf("lstat paths %q do not go through the host root", seen)
	}
}

func TestCheckMountedRejectsSymlinkedParent(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(base, "realDir")
	if err := os.MkdirAll(filepath.Join(realDir, "data"), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skip("symlinks unavailable")
	}
	mounts := []string{"/", realDir}
	if err := checkMounted(filepath.Join(realDir, "data"), mounts, "", os.Lstat); err != nil {
		t.Fatalf("realDir path rejected: %v", err)
	}
	err = checkMounted(filepath.Join(link, "data"), mounts, "", os.Lstat)
	if !errors.Is(err, ErrNotMounted) || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("err = %v, want symlink rejection", err)
	}
}
