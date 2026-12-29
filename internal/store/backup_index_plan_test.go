package store

import (
	"context"
	"strings"
	"testing"
)

func TestLastVolumeBackupStatusUsesPartialIndex(t *testing.T) {
	db := openTestDB(t)
	rows, err := db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+lastVolumeBackupStatusSQL, "app", "data", ContinuousCopyMarker)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(plan, "; ")
	if !strings.Contains(got, "idx_backup_history_service_volume") {
		t.Fatalf("plan = %q, want the volume partial index", got)
	}
}
