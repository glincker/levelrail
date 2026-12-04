package store

import (
	"context"
	"testing"
	"time"
)

func TestSetDatabaseBackupSkip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	at := time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ reason, wantAt string }{{"stopped", "2026-08-15T03:00:00Z"}, {"", ""}} {
		if err := db.SetDatabaseBackupSkip(ctx, "main", tc.reason, at); err != nil {
			t.Fatalf("set skip: %v", err)
		}
		got, err := db.GetDesiredDatabase(ctx, "main")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got.BackupSkipReason != tc.reason || got.BackupSkippedAt != tc.wantAt {
			t.Errorf("skip = %q at %q, want %q at %q", got.BackupSkipReason, got.BackupSkippedAt, tc.reason, tc.wantAt)
		}
	}
}
