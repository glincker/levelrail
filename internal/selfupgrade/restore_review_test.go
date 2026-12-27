package selfupgrade

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRestoreFromPointAbortPutsCurrentReleaseBack(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name       string
		unitFails  bool
		blockSwap  bool
		wantKeptAs string
	}{
		{name: "database restore fails after unit"},
		{name: "unit reload fails after write", unitFails: true},
		{name: "current binary cannot be put back", blockSwap: true, wantKeptAs: ".pre-restore"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newFakeHost(t)
			d := h.deps()
			rp := NewRestorePoints(h.dir)
			old, unit := filepath.Join(h.dir, "old-bin"), filepath.Join(h.dir, "live.service")
			h.write(old, "OLD")
			h.write(unit, "old-unit")
			if _, err := rp.Create(RestorePoint{ID: "rp-1", Version: "v0.4.0", Schema: 10, CreatedAt: time.Now()}, h.liveDB, old, unit); err != nil {
				t.Fatal(err)
			}
			h.write(h.bin, "NEW")
			h.write(unit, "new-unit")
			h.dbSchema = 11
			d.RestoreUnit = func(_ context.Context, saved string) error {
				if strings.HasSuffix(saved, UnitBackupSuffix) {
					h.write(unit, h.read(saved))
					return nil
				}
				h.write(saved+UnitBackupSuffix, h.read(unit))
				h.write(unit, h.read(saved))
				if tc.unitFails {
					return boom
				}
				return nil
			}
			if tc.blockSwap { // the fake start reads the binary, which this case turns into a directory
				d.Start = func(context.Context) error { return nil }
			}
			d.RestoreDB = func(context.Context, string) (string, error) {
				if tc.blockSwap { // a non-empty directory cannot be renamed over
					if err := os.Remove(h.bin); err != nil {
						t.Fatal(err)
					}
					if err := os.MkdirAll(filepath.Join(h.bin, "x"), 0o750); err != nil {
						t.Fatal(err)
					}
				}
				return "", boom
			}
			_, err := RestoreFromPoint(context.Background(), d, rp, "rp-1", "rp-att", "tester", "v0.5.0")
			if !errors.Is(err, boom) {
				t.Fatalf("err %v", err)
			}
			if got := h.read(unit); got != "new-unit" {
				t.Fatalf("unit %q, want the current one", got)
			}
			if _, serr := os.Stat(rp.UnitPath("rp-1") + UnitBackupSuffix); !os.IsNotExist(serr) {
				t.Fatalf("unit copy left behind: %v", serr)
			}
			if tc.wantKeptAs != "" {
				if got := h.read(h.bin + tc.wantKeptAs); got != "NEW" {
					t.Fatalf("kept binary %q", got)
				}
				return
			}
			if got := h.read(h.bin); got != "NEW" {
				t.Fatalf("binary %q, want the current one", got)
			}
		})
	}
}
