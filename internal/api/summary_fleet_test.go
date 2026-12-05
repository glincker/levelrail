package api

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestFleetSummaryRoutesAreInstanceOnly(t *testing.T) {
	for _, k := range []string{"GET /api/v1/backups/summary", "GET /api/v1/security/summary", "GET /api/v1/slo/summary", "GET /api/v1/cloud/summary"} {
		if tenantRoutes[k] {
			t.Errorf("%s must stay closed to non-default org members", k)
		}
	}
}

func TestSummarizeBackups(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	health := []backup.ResourceHealth{
		{LastBackup: &backup.HealthBackup{At: "2026-12-01T10:00:00Z"}, LastDrill: &backup.DrillSummary{At: "2026-11-30T00:00:00Z", Status: "passed"}},
		{LastBackup: &backup.HealthBackup{At: "2026-11-29T12:00:00Z"}, LastFinished: &backup.HealthBackup{At: "2026-12-01T03:00:00Z", Status: store.BackupStatusFailed}},
		{},
	}
	got := summarizeBackups(backup.CoverageSummary{Total: 3, Protected: 2, Unprotected: 1}, health, now)
	if got.LastSuccess != "2026-12-01T10:00:00Z" || got.LastFailure != "2026-12-01T03:00:00Z" {
		t.Errorf("times: %+v", got)
	}
	if got.OldestLatestAgeSeconds != int64(48*time.Hour/time.Second) || got.LastDrillStatus != "passed" || got.Unprotected != 1 {
		t.Errorf("summary: %+v", got)
	}
}

func TestSummarizeSLO(t *testing.T) {
	burn := func(v float64) *float64 { return &v }
	cfg := &alerting.SLOConfig{Objective: alerting.SLOAvailability, Target: 99.9}
	rules := []alerting.Rule{
		{Kind: alerting.KindSLOBurn, ResourceID: "service:a", SLO: cfg, Enabled: true, Firing: true, Severity: alerting.SeverityCritical, LastValue: burn(20)},
		{Kind: alerting.KindSLOBurn, ResourceID: "service:b", SLO: cfg, Enabled: true, LastValue: burn(0.2)},
		{Kind: alerting.KindSLOBurn, ResourceID: "service:c", SLO: cfg, Enabled: false, Firing: true},
		{Kind: alerting.KindThreshold, ResourceID: "service:d"},
	}
	got := summarizeSLO(rules, time.Now())
	if got.Rules != 2 || got.Firing != 1 || got.Paging != 1 || got.Healthy != 1 || got.Worst[0].App != "a" {
		t.Errorf("summary: %+v", got)
	}
}

func TestSummarizeCloudAccounts(t *testing.T) {
	got := summarizeCloudAccounts([]store.CloudAccount{
		{ID: "1", Provider: "aws", Status: "active"}, {ID: "2", Provider: "aws", Status: "error"}, {ID: "3", Provider: "oracle", Status: "active"},
	})
	if got.Total != 3 || len(got.Providers) != 2 || got.Providers[0].ByStatus["error"] != 1 {
		t.Errorf("summary: %+v", got)
	}
}

func TestCachedSummaryKeysAreIsolated(t *testing.T) {
	rt := &Router{}
	var calls atomic.Int32
	compute := func(string) func(context.Context) (any, error) {
		return func(context.Context) (any, error) { calls.Add(1); return "x", nil }
	}
	// Without a TTL the cache is bypassed, so each call computes.
	for i := 0; i < 2; i++ {
		if _, err := rt.cachedSummary(context.Background(), "k", compute("k")); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("expected bypass without TTL, got %d computes", calls.Load())
	}
}
