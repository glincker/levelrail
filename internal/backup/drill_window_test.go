package backup

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestStaleDrillsAndRPO(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	ts := func(ago time.Duration) string { return now.Add(-ago).Format(time.RFC3339) }
	day := 24 * time.Hour
	rows := []ResourceHealth{
		{Kind: store.BackupResourceKindVolume, AppName: "web", ResourceName: "data", LastBackup: &HealthBackup{At: ts(2 * day)}, LastVerifiedRestore: &DrillSummary{At: ts(20 * day)}},
		{Kind: store.BackupResourceKindDatabase, ResourceName: "db", LastBackup: &HealthBackup{At: ts(day)}, LastVerifiedRestore: &DrillSummary{At: ts(day)}},
		{Kind: store.BackupResourceKindDatabase, ResourceName: "new", LastBackup: &HealthBackup{At: ts(day)}},
		{Kind: store.BackupResourceKindDatabase, ResourceName: "old", LastBackup: &HealthBackup{At: ts(30 * day)}},
		{Kind: store.BackupResourceKindDatabase, ResourceName: "none"},
	}
	got := StaleDrills(rows, now, 14*day)
	if len(got) != 2 || got[0].Resource != "web/data" || got[1].Resource != "old" {
		t.Fatalf("stale = %+v", got)
	}
	if StaleDrills(rows, now, 0) != nil {
		t.Fatal("zero window must disable the check")
	}
	if d, ok := RPO(rows[0], now); !ok || d != 2*day {
		t.Fatalf("rpo = %v %v", d, ok)
	}
	if _, ok := RPO(rows[4], now); ok {
		t.Fatal("no backup has no rpo")
	}
}
