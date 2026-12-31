package store

import (
	"context"
	"testing"
	"time"
)

func TestRecentBackupHistoryForDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	target := seedBackupTarget(t, db)
	for _, name := range []string{"a", "b"} {
		got, err := db.RecentBackupHistoryForDatabases(ctx, []string{name}, 1)
		if err != nil || len(got) != 0 {
			t.Fatalf("empty %s = %v, %v", name, got, err)
		}
	}
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"a", "a", "a", "b"} {
		h := BackupHistory{ID: string(rune('1' + i)), DatabaseName: name, TargetID: target.ID, StartedAt: base.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)}
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.RecentBackupHistoryForDatabases(ctx, []string{"a", "b", "none"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(got["a"]) != 2 || got["a"][0].ID != "3" || got["a"][1].ID != "2" || len(got["b"]) != 1 {
		t.Fatalf("got %+v", got)
	}
}
