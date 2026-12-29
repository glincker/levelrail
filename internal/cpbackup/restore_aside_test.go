package cpbackup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStageSwapAgesWALWithItsCopy(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "levelrail.db")
	restored := filepath.Join(dir, "restored.db")
	writeFile(t, restored, "restored")
	writeFile(t, live, "current")
	writeFile(t, live+".pre-restore", "earlier")
	writeFile(t, live+".pre-restore-wal", "earlier wal")
	now := time.Date(2026, 9, 25, 2, 0, 0, 0, time.UTC)

	p, err := stageSwap(restored, live, RestoreOptions{Now: func() time.Time { return now }})
	defer p.cleanup()
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, live+".pre-restore-20260925T020000Z-wal"); got != "earlier wal" {
		t.Fatalf("aged wal = %q", got)
	}
	if _, err := os.Stat(live + ".pre-restore-wal"); !os.IsNotExist(err) {
		t.Fatalf("earlier wal left beside the new copy: %v", err)
	}
}
