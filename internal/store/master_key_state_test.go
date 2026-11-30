package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
