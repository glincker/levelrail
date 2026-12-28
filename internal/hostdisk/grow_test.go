package hostdisk

import (
	"context"
	"os"
	"strconv"
	"testing"
)

type fakeHost struct {
	source string
	files  map[string]string
	fsSize int64
}

func (f fakeHost) Run(_ context.Context, _ string, _ ...string) ([]byte, int, error) {
	return []byte(f.source), 0, nil
}

func (f fakeHost) ReadFile(name string) ([]byte, error) {
	v, ok := f.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(v), nil
}

func (f fakeHost) ReadDir(string) ([]string, error) { return []string{"sda1", "queue"}, nil }

func (f fakeHost) FilesystemBytes(string) (int64, error) { return f.fsSize, nil }

func TestInspect(t *testing.T) {
	const gib = int64(1 << 30)
	sectors := func(n int64) string { return strconv.FormatInt(n*gib/sectorBytes, 10) }
	files := map[string]string{
		"/sys/class/block/sda1/partition": "1",
		"/sys/class/block/sda1/start":     "2048",
		"/sys/class/block/sda1/size":      sectors(20),
		"/sys/class/block/sda/size":       sectors(40),
	}
	for _, tc := range []struct {
		name, source string
		grow         bool
	}{
		{"disk was resized", "/dev/sda1 ext4", true},
		{"lvm refused", "/dev/mapper/vg-root ext4", false},
		{"btrfs refused", "/dev/sda1 btrfs", false},
	} {
		p, err := Inspect(context.Background(), fakeHost{source: tc.source, files: files, fsSize: 20 * gib}, gib)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if p.CanGrow != tc.grow || (!p.CanGrow && p.Reason == "") {
			t.Errorf("%s: %+v", tc.name, p)
		}
	}
}

func TestParentDisk(t *testing.T) {
	for part, want := range map[string]string{"sda1": "sda", "vda15": "vda", "nvme0n1p2": "nvme0n1", "mmcblk0p1": "mmcblk0"} {
		if got := parentDisk(part); got != want {
			t.Errorf("parentDisk(%q) = %q, want %q", part, got, want)
		}
	}
}
