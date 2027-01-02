// Package storetest holds shared store helpers for tests.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// template migrates once per test binary and keeps the resulting database bytes.
var template = sync.OnceValues(func() (data []byte, err error) {
	dir, err := os.MkdirTemp("", "storetest-template-")
	if err != nil {
		return nil, fmt.Errorf("create template dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "template.db")
	db, err := store.Open(context.Background(), path)
	if err != nil {
		return nil, fmt.Errorf("open template: %w", err)
	}
	// Checkpoint so the single file is complete without its -wal sidecar.
	_, err = db.ExecContext(context.Background(), `PRAGMA wal_checkpoint(TRUNCATE)`)
	if err = errors.Join(err, db.Close()); err != nil {
		return nil, fmt.Errorf("finish template: %w", err)
	}
	return os.ReadFile(path) //nolint:gosec // test-only path from os.MkdirTemp
})

// Open returns a fresh store in a temp dir, closed when the test ends.
func Open(t testing.TB) *store.DB {
	t.Helper()
	data, err := template()
	if err != nil {
		t.Fatalf("migrated template: %v", err)
	}
	path := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write template copy: %v", err)
	}
	db, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
