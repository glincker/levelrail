package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

type argLima struct {
	*fakeLima
	seen *[][]string
}

func (l argLima) Run(ctx context.Context, args ...string) ([]byte, error) {
	*l.seen = append(*l.seen, args)
	return l.fakeLima.Run(ctx, args...)
}

// The guest commands are run for real against a temp dir standing in for the guest root.
func TestVMUpgradeKeepsBackupOfFailedRollback(t *testing.T) {
	e, f := runningVM(t)
	root := t.TempDir()
	failed, stale := vmGuestRoot+"/"+vmBackupPrefix+"20260101T000000Z", vmBackupPrefix+"20250101T000000Z"
	for _, d := range []string{filepath.Base(failed), stale} {
		if err := os.Mkdir(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var seen [][]string
	e.runner = argLima{f, &seen}
	if err := e.recordUpgrade(&vmruntime.UpgradeBackup{Path: failed, Result: vmUpgradeRollbackFailed}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"recover", "--keep"}, {"upgrade", "--control-plane-bin", fakeBin(t)}} {
		if code, out, errs := runVMCmd(e, nil, args...); code != exitOK {
			t.Fatalf("%v: %d %s %s", args, code, out, errs)
		}
	}
	ran := 0
	for _, a := range seen {
		line := strings.Join(a, " ")
		if !strings.Contains(line, `touch "$1/$2"`) && !strings.Contains(line, "sudo find "+vmGuestRoot) {
			continue
		}
		guest := append([]string(nil), a[4:]...) // drop: shell <vm> -- sudo
		for i := range guest {
			guest[i] = strings.Replace(guest[i], vmGuestRoot, root, 1)
		}
		if out, err := exec.Command(guest[0], guest[1:]...).CombinedOutput(); err != nil { //nolint:gosec // commands built by the code under test
			t.Fatalf("%v: %v %s", guest, err, out)
		}
		ran++
	}
	if ran != 2 || !exists(filepath.Join(root, filepath.Base(failed))) || exists(filepath.Join(root, stale)) {
		t.Fatalf("ran %d, want the failed backup kept and the stale one pruned: %v", ran, f.calls)
	}
}

func TestVMUpgradeFailedBackupIsRemovedBeforeRestart(t *testing.T) {
	e, f := runningVM(t)
	e.runner = failingLima{f, "cp -a " + vmGuestData, errors.New("disk full")}
	code, _, errs := runVMCmd(e, nil, "upgrade", "--control-plane-bin", fakeBin(t))
	calls := strings.Join(f.calls, "\n")
	removed := strings.Index(calls, "sudo rm -rf "+vmGuestRoot+"/"+vmBackupPrefix)
	started := strings.LastIndex(calls, "systemctl start "+vmGuestUnit)
	if code == exitOK || !strings.Contains(errs, "backup failed") || removed < 0 || started < removed {
		t.Fatalf("%d %s %v", code, errs, f.calls)
	}
}
