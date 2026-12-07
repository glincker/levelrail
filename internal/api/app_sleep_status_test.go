package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/statuspage"
)

func TestWithSleepStatusBucketsAsleepApart(t *testing.T) {
	stopped := appStatusSummary{Label: "Stopped", Variant: "muted"}
	failing := appStatusSummary{Label: "Attention needed", Variant: "destructive"}
	cases := []struct {
		name     string
		sum      appStatusSummary
		sleeping bool
		want     string
	}{
		{"asleep is not stopped", stopped, true, appBucketAsleep},
		{"stopped by hand stays stopped", stopped, false, appBucketStopped},
		{"a failure still wins", failing, true, appBucketFailing},
	}
	for _, c := range cases {
		if got := appStatusBucket(withSleepStatus(c.sum, c.sleeping)); got != c.want {
			t.Errorf("%s: bucket = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStatusPageCountsSleepingAppAsOperational(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SetAppSleepIdle(ctx, "napper", 15, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "napper", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := rt.StatusPageAppStatus(ctx, "napper")
	if err != nil || got != statuspage.Operational {
		t.Fatalf("status = %q, %v, want operational", got, err)
	}
}

func TestStatusPageShowsFailedWakeAsOutage(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SetAppSleepIdle(ctx, "napper", 15, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "napper", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleepWakeError(ctx, "napper", "image pull failed", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := rt.StatusPageAppStatus(ctx, "napper")
	if err != nil || got != statuspage.Outage {
		t.Fatalf("status = %q, %v, want outage", got, err)
	}
}

func TestWakeHoldCoversTheDeployStabilityWindow(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.deployGateDefaults.StableWindow = 10 * time.Second
	cfg := appsleep.Config{HoldMax: 15 * time.Second}
	if got := rt.holdWithStableWindow(context.Background(), "x", cfg, 10*time.Second); got != 15*time.Second {
		t.Fatalf("hold = %v, want capped at 15s", got)
	}
	cfg.HoldMax = time.Minute
	if got := rt.holdWithStableWindow(context.Background(), "x", cfg, 10*time.Second); got != 20*time.Second {
		t.Fatalf("hold = %v, want 20s", got)
	}
}
