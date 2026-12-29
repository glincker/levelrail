package rollback

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
)

func writeListedBackup(t *testing.T, dataDir, sum string) string {
	t.Helper()
	dir := filepath.Join(dataDir, cpbackup.DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "levelrail-20260102T030405Z.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range []string{`CREATE TABLE schema_migrations (version INTEGER)`, `INSERT INTO schema_migrations VALUES (7)`} {
		if _, err := db.ExecContext(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path+".sha256", []byte(sum), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListBackups_SecondPlanReadsNoBackup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	path := writeListedBackup(t, dir, strings.Repeat("a", 64))
	first, err := ListBackups(ctx, dir)
	if err != nil || len(first) != 1 || first[0].SchemaVersion != 7 {
		t.Fatalf("first = %+v, %v", first, err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Same size and time: any read of the file after this would fail and report -1.
	if err := os.WriteFile(path, make([]byte, fi.Size()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	second, err := ListBackups(ctx, dir)
	if err != nil || len(second) != 1 || second[0].SchemaVersion != 7 {
		t.Fatalf("second = %+v, %v", second, err)
	}
	// A new checksum means new content, so it is read again.
	if err := os.WriteFile(path+".sha256", []byte(strings.Repeat("b", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	third, err := ListBackups(ctx, dir)
	if err != nil || len(third) != 1 || third[0].SchemaVersion != -1 {
		t.Fatalf("third = %+v, %v", third, err)
	}
}

func TestListBackups_ChangedOrFailedBackupIsNotOffered(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(path string) error
	}{
		{"truncated", func(path string) error { return os.Truncate(path, 100) }},
		{"replaced at the same size", func(path string) error {
			fi, err := os.Stat(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(path, make([]byte, fi.Size()), 0o600); err != nil {
				return err
			}
			later := fi.ModTime().Add(time.Minute)
			return os.Chtimes(path, later, later)
		}},
		{"failed verification", func(path string) error {
			return os.WriteFile(path+".verified", []byte(`{"ok":false,"verified_at":"2026-01-02T03:04:05Z"}`), 0o600)
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			dir := t.TempDir()
			path := writeListedBackup(t, dir, strings.Repeat("a", 64))
			if got, err := ListBackups(ctx, dir); err != nil || len(got) != 1 || got[0].SchemaVersion != 7 {
				t.Fatalf("before = %+v, %v", got, err)
			}
			if err := tc.change(path); err != nil {
				t.Fatal(err)
			}
			if got, err := ListBackups(ctx, dir); err != nil || len(got) != 1 || got[0].SchemaVersion != -1 {
				t.Fatalf("after = %+v, %v, want schema -1", got, err)
			}
		})
	}
}
