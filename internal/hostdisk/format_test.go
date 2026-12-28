package hostdisk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type exitErr int

func (e exitErr) Error() string { return "exit" }
func (e exitErr) ExitCode() int { return int(e) }

const lsblk = `{"blockdevices":[
{"name":"sda","type":"disk","size":100,"children":[{"name":"sda1","type":"part"}]},
{"name":"sdb","type":"disk","size":"200","ro":"0","rm":false,"fstype":null},
{"name":"sdc","type":"disk","size":300,"fstype":"ext4"}]}`

func TestPlanAndApplyOnlyBlankDisks(t *testing.T) {
	dir := t.TempDir()
	fstab := filepath.Join(dir, "fstab")
	if err := os.WriteFile(fstab, []byte("# fstab"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sdb", "holders"), 0o750); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(dir, "sdb-dev")
	if err := os.MkdirAll(disk, 0o750); err != nil {
		t.Fatal(err)
	}
	disk = filepath.Join(disk, "sdb")
	content := make([]byte, 200)
	if err := os.WriteFile(disk, content, 0o600); err != nil {
		t.Fatal(err)
	}
	blank := error(exitErr(2))
	var ran []string
	h := &Formatter{goos: "linux", fstab: fstab, sysBlock: dir, dev: filepath.Dir(disk), run: func(_ context.Context, argv ...string) ([]byte, error) {
		ran = append(ran, argv[0])
		switch {
		case argv[0] == "lsblk":
			return []byte(lsblk), nil
		case argv[0] == "blkid" && argv[1] == "-p":
			return nil, blank
		case argv[0] == "blkid":
			return []byte("u-1\n"), nil
		case argv[0] == "mount":
			return nil, errors.New("boom")
		}
		return nil, nil
	}}
	ctx, base := context.Background(), filepath.Join(dir, "mnt")
	if _, err := h.Plan(ctx, "sda", base); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("partitioned disk: %v", err)
	}
	if _, err := h.Plan(ctx, "sdc", base); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("formatted disk: %v", err)
	}
	p, err := h.Plan(ctx, "sdb", base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Apply(ctx, "sdb", base, "stale"); !errors.Is(err, ErrChanged) {
		t.Errorf("stale fingerprint: %v", err)
	}
	if strings.Contains(strings.Join(ran, " "), "mkfs") {
		t.Fatal("formatted before a matching confirmation")
	}
	if _, err := h.Apply(ctx, "sdb", base, p.Fingerprint); err == nil {
		t.Fatal("mount failure not reported")
	}
	if got, _ := os.ReadFile(fstab); string(got) != "# fstab" { //nolint:gosec // file in the test temp dir
		t.Errorf("fstab not restored: %q", got)
	}
	// blkid still finds nothing: raw data has no signature.
	content[120] = 1
	if err := os.WriteFile(disk, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Plan(ctx, "sdb", base); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("disk with unknown data: %v", err)
	}
	if err := os.Remove(disk); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Plan(ctx, "sdb", base); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("unreadable disk: %v", err)
	}
	blank = nil
	if _, err := h.Plan(ctx, "sdb", base); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("signature found by blkid: %v", err)
	}
}
