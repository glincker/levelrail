package backup

import (
	"testing"
	"time"
)

func TestDerivePostureMeasuresAndFlagsTargets(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	rows := []CoverageRow{
		{Kind: "database", Name: "orders", State: CoverageVerified, LastBackupAt: now.Add(-2 * time.Hour).Format(time.RFC3339), LastVerifiedDurationMS: 90000},
		{Kind: "database", Name: "logs", State: CoverageUnprotected},
		{Kind: "database", Name: "tmp", Scratch: true, State: CoverageUnprotected},
	}
	targets := PostureTargets{PerResource: map[string]PostureTarget{"database/orders": {RPO: time.Hour}}}
	got, sum := DerivePosture(rows, targets, now)
	if sum.Total != 2 || sum.OverTarget != 1 || sum.Unprotected != 1 {
		t.Fatalf("summary %+v", sum)
	}
	if got[0].Name != "orders" || got[0].State != PostureOverTarget || *got[0].RPOSeconds != 7200 || *got[0].RTOSeconds != 90 {
		t.Fatalf("row %+v", got[0])
	}
	if bps := MeasureThroughput([]DrillSummary{{Status: "passed", Bytes: 1000, DurationMS: 2000}}); bps != 500 {
		t.Fatalf("throughput %v", bps)
	}
	if s, ok := EstimateRestoreSeconds(5000, 500); !ok || s != 11 {
		t.Fatalf("estimate %d %v", s, ok)
	}
}
