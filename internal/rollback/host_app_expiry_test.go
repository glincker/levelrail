package rollback

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/glincker/levelrail/internal/store" // registers the sqlite driver
)

func TestSwapInBackup_KeepsStoppedAppExpiries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	live, backup := filepath.Join(dir, "live.db"), filepath.Join(dir, "backup.db")
	for _, p := range []string{live, backup} {
		db, err := sql.Open("sqlite", "file:"+p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `CREATE TABLE app_expiry (app_name TEXT PRIMARY KEY, stopped_at TEXT NOT NULL DEFAULT '', kept_reason TEXT NOT NULL DEFAULT '', claimed_at TEXT NOT NULL DEFAULT '')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO app_expiry (app_name, stopped_at) VALUES ('a', '2026-01-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `CREATE TABLE pending_teardowns (name TEXT); INSERT INTO pending_teardowns VALUES ('a')`); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
	}
	// A backup that cannot be prepared must leave the live file where it is.
	broken := filepath.Join(dir, "broken.db")
	if err := os.WriteFile(broken, []byte("not a database at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(live) //nolint:gosec // G304: a file in the test temp folder
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SwapInBackup(live, broken, time.Now()); err == nil {
		t.Fatal("a damaged backup was swapped in")
	}
	if after, err := os.ReadFile(live); err != nil || !bytes.Equal(before, after) { //nolint:gosec // G304: a file in the test temp folder
		t.Fatalf("the live database changed: %v", err)
	}
	if left, _ := filepath.Glob(live + ".*"); len(left) != 0 {
		t.Fatalf("left behind %v", left)
	}
	if _, err := SwapInBackup(live, backup, time.Now()); err != nil {
		t.Fatal(err)
	}
	db, _ := sql.Open("sqlite", "file:"+live)
	defer func() { _ = db.Close() }()
	var got string
	if err := db.QueryRowContext(ctx, `SELECT kept_reason FROM app_expiry WHERE app_name = 'a'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "restored from backup" {
		t.Fatalf("kept_reason = %q after a rollback swap", got)
	}
	var owed int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pending_teardowns`).Scan(&owed); err != nil || owed != 0 {
		t.Fatalf("teardowns = %d, %v, want the old ones dropped", owed, err)
	}
}

// A log that could not be moved still holds changes of the live database, so it must survive the undo.
func TestSwapInBackup_UndoesAfterASideFileCannotMove(t *testing.T) {
	t.Parallel()
	for _, blocked := range dbSideFiles {
		t.Run(blocked, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			dir := t.TempDir()
			live, backup := filepath.Join(dir, "live.db"), filepath.Join(dir, "backup.db")
			db, err := sql.Open("sqlite", "file:"+backup)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `CREATE TABLE other (id INTEGER)`); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			for _, s := range []string{"", "-wal", "-shm"} {
				if err := os.WriteFile(live+s, []byte("live"+s), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			// A folder at the target makes the rename fail.
			if err := os.Mkdir(live+".before-rollback-"+now.UTC().Format("20060102T150405Z")+blocked, 0o750); err != nil {
				t.Fatal(err)
			}
			if _, err := SwapInBackup(live, backup, now); err == nil {
				t.Fatal("no error although a side file could not be moved")
			}
			for _, s := range []string{"", "-wal", "-shm"} {
				if got, err := os.ReadFile(live + s); err != nil || string(got) != "live"+s { //nolint:gosec // G304: a file in the test temp folder
					t.Errorf("live%s = %q, %v, want it back unchanged", s, got, err)
				}
			}
		})
	}
}
