package integrity

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSwapKeepsWALWithPreviousDatabase(t *testing.T) {
	ctx := context.Background()
	snap := filepath.Join(t.TempDir(), "snap.db")
	db := openDB(t, t.TempDir())
	if _, _, err := db.SnapshotTo(ctx, snap); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	live := filepath.Join(dataDir, dbFile)
	for path, content := range map[string]string{live: "old", live + "-wal": "committed rows"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	aside, _, err := Swap(ctx, dataDir, dbFile, snap, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(aside + "-wal"); err != nil || string(got) != "committed rows" { //nolint:gosec // test path
		t.Fatalf("kept wal = %q, %v", got, err)
	}
	if _, err := os.Stat(live + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("old wal left beside the restored database: %v", err)
	}
}
