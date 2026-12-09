package napmem

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type fakeHost struct {
	swap, frozen bool
	current      int64
	after        int64
	reclaimErr   error
}

func (f *fakeHost) SwapActive() bool              { return f.swap }
func (f *fakeHost) Dir(id string) (string, bool)  { return id, id != "unknown" }
func (f *fakeHost) Frozen(string) bool            { return f.frozen }
func (f *fakeHost) Current(string) (int64, error) { return f.current, nil }
func (f *fakeHost) Reclaim(string, int64) error {
	f.current = f.after
	return f.reclaimErr
}

func TestRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		host fakeHost
		id   string
		want int64
	}{
		{"freed", fakeHost{swap: true, frozen: true, current: 214, after: 1}, "a", 213},
		{"partial", fakeHost{swap: true, frozen: true, current: 214, after: 100, reclaimErr: syscall.EAGAIN}, "a", 114},
		{"no swap", fakeHost{frozen: true, current: 214, after: 1}, "a", 0},
		{"woken", fakeHost{swap: true, current: 214, after: 1}, "a", 0},
		{"no cgroup", fakeHost{swap: true, frozen: true, current: 214, after: 1}, "unknown", 0},
		{"denied", fakeHost{swap: true, frozen: true, current: 214, after: 214, reclaimErr: os.ErrPermission}, "a", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Release(&tc.host, []string{tc.id}, DefaultChunkBytes, nil)
			if got != tc.want || ok != (tc.want > 0) {
				t.Fatalf("Release = %d, %t; want %d", got, ok, tc.want)
			}
		})
	}
}

func TestCgroupDirNeedsExactlyOneLayout(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("a", 64)
	write := func(path string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := CgroupFS{Root: root}
	write(filepath.Join(root, "cgroup.controllers"))
	if _, ok := c.Dir(id); ok {
		t.Fatal("found a cgroup that does not exist")
	}
	systemd := filepath.Join(root, "system.slice", "docker-"+id+".scope")
	write(filepath.Join(systemd, "memory.current"))
	write(filepath.Join(systemd, "memory.reclaim"))
	if dir, ok := c.Dir(id); !ok || dir != systemd {
		t.Fatalf("Dir = %q, %t", dir, ok)
	}
	write(filepath.Join(root, "docker", id, "memory.current"))
	write(filepath.Join(root, "docker", id, "memory.reclaim"))
	if _, ok := c.Dir(id); ok {
		t.Fatal("two layouts must be refused")
	}
}
