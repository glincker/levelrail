package store

import (
	"context"
	"testing"
)

func TestUpsertLogArchivePolicyClearsErrorOnTargetChange(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	first := seedBackupTarget(t, db)
	second := newTestBackupTarget()
	second.ID, second.Name = "bkt_second", "second"
	if err := db.SaveBackupTarget(ctx, second); err != nil {
		t.Fatal(err)
	}
	p := LogArchivePolicy{ID: "lap1", AppName: "", TargetID: first.ID, Enabled: true, IntervalSeconds: 60, CreatedAt: "2026-12-12T00:00:00Z"}
	if err := db.UpsertLogArchivePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordLogArchivePolicyRun(ctx, "lap1", "2026-12-12T00:01:00Z", 1, "dial failed"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertLogArchivePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, _ := db.GetLogArchivePolicy(ctx, "")
	if got.LastError == "" {
		t.Fatal("same destination must keep its error")
	}
	p.TargetID = second.ID
	if err := db.UpsertLogArchivePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetLogArchivePolicy(ctx, "")
	if got.LastError != "" {
		t.Fatalf("destination change must clear the stale error, got %q", got.LastError)
	}
}
