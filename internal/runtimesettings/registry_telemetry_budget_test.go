package runtimesettings

import (
	"context"
	"testing"
)

func TestTelemetryBudgetResolves(t *testing.T) {
	ctx := context.Background()
	const gib = int64(1) << 30
	env := map[string]string{}
	s := New(nil, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	for disk, want := range map[int64]int64{5 * gib: gib, 30 * gib: 30 * gib / 100 * 10, 900 * gib: 5 * gib, 0: 5 * gib} {
		if got := s.TelemetryBudget(ctx, disk); got.Bytes != want || !got.Auto || got.Enforce {
			t.Errorf("disk %d: %+v, want %d bytes, auto, warn only", disk, got, want)
		}
	}
	if err := s.SetDefault(KeyTelemetryBudgetEnforce, "true"); err != nil {
		t.Fatal(err)
	}
	if !s.TelemetryBudget(ctx, gib).Enforce || s.Source(ctx, KeyTelemetryBudgetEnforce) != SourceDefault {
		t.Error("a new install should enforce by default")
	}
	env["APP_TELEMETRY_DISK_BUDGET_ENFORCE"] = "false"
	env["APP_TELEMETRY_DISK_BUDGET_MB"] = "0"
	if got := s.TelemetryBudget(ctx, gib); got.Enforce || got.Bytes != 0 || got.Auto {
		t.Errorf("env must beat the default: %+v", got)
	}
	for _, bad := range []int{-2, 1, 63} {
		if CheckTelemetryBudgetMB(bad) == nil {
			t.Errorf("%d accepted", bad)
		}
	}
}
