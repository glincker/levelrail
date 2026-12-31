package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWrappedDEKsFileSpecialPath(t *testing.T) {
	ctx := context.Background()
	plain := filepath.Join(t.TempDir(), "plain.db")
	db, err := Open(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveServiceDEK(ctx, "b", []byte("wb")); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveServiceDEK(ctx, "a", []byte("wa")); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	// Store.Open itself cannot take such a path, so the finished file is moved there.
	path := filepath.Join(t.TempDir(), "dir with space?#%x", "snap shot.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(plain, path); err != nil {
		t.Fatal(err)
	}
	rows, err := WrappedDEKsFile(ctx, path)
	if err != nil {
		t.Fatalf("read snapshot at a path with special characters: %v", err)
	}
	if len(rows) != 2 || rows[0].ServiceName != "a" || string(rows[0].Wrapped) != "wa" || rows[1].ServiceName != "b" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestWrappedDEKsIncludeTerminalRecordingKeys(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	addTerminalRecording(t, db, TerminalRecording{ID: "rec", AppName: "web", WrappedKey: []byte("wr"), StartedAt: time.Now().UTC()}, 10)

	check := func(when string, rows []WrappedServiceDEK, err error, want int) {
		t.Helper()
		if err != nil || len(rows) != want {
			t.Fatalf("%s: rows = %+v, %v, want %d", when, rows, err, want)
		}
		if want == 1 && (rows[0].ServiceName != "terminal recording rec" || string(rows[0].Wrapped) != "wr") {
			t.Fatalf("%s: rows = %+v", when, rows)
		}
	}
	rows, err := db.WrappedDEKs(ctx)
	check("live database", rows, err, 1)
	rows, err = WrappedDEKsFile(ctx, path)
	check("snapshot", rows, err, 1)

	if _, err := db.ExecContext(ctx, `DROP TABLE terminal_recordings`); err != nil {
		t.Fatal(err)
	}
	rows, err = WrappedDEKsFile(ctx, path)
	check("snapshot from an older version", rows, err, 0)
}
