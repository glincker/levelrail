package selfupgrade

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRestorePointFailureKeepsCurrentReleaseRunning(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name     string
		sabotage func(d *Deps)
	}{
		{"database restore fails", func(d *Deps) {
			d.RestoreDB = func(context.Context, string) (string, error) { return "", boom }
		}},
		{"unit restore fails", func(d *Deps) {
			d.RestoreUnit = func(context.Context, string) error { return boom }
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newFakeHost(t)
			d := h.deps()
			rp := NewRestorePoints(h.dir)
			old := filepath.Join(h.dir, "old-bin")
			h.write(old, "OLD")
			unit := filepath.Join(h.dir, "unit-src")
			h.write(unit, "unit")
			if _, err := rp.Create(RestorePoint{ID: "rp-1", Version: "v0.4.0", Schema: 10, CreatedAt: time.Now()}, h.liveDB, old, unit); err != nil {
				t.Fatal(err)
			}
			h.write(h.bin, "NEW")
			h.write(h.liveDB, "db-v11")
			h.dbSchema = 11
			tc.sabotage(&d)
			got, err := RestoreFromPoint(context.Background(), d, rp, "rp-1", "rp-att", "tester", "v0.5.0")
			if !errors.Is(err, boom) || got.Outcome != OutcomeFailed || got.DatabaseRestored {
				t.Fatalf("outcome %s restored %v err %v", got.Outcome, got.DatabaseRestored, err)
			}
			if h.read(h.bin) != "NEW" || h.read(h.liveDB) != "db-v11" || !h.running {
				t.Fatalf("binary %q db %q running %v, want the current release started", h.read(h.bin), h.read(h.liveDB), h.running)
			}
			if _, err := os.Stat(h.bin + ".pre-restore"); !os.IsNotExist(err) {
				t.Fatalf("kept binary left behind: %v", err)
			}
		})
	}
}
