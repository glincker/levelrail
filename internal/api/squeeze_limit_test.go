package api

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/squeeze"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestSqueezeLimitApplyRevertAndOOM(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	ctx := context.Background()
	now := time.Now().UTC()
	const mib = int64(1 << 20)
	policy := squeeze.LimitPolicy{MarginPercent: 25, MinData: 2 * time.Hour, OOMWindow: 24 * time.Hour}
	svc := store.DesiredService{Name: "web", Image: "nginx:1", Port: 80, Resources: &store.ServiceResources{MemoryBytes: 1024 * mib}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	memory := func() int64 {
		t.Helper()
		got, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return got.Resources.MemoryBytes
	}

	var refused squeezeRefusal
	if _, _, _, err := rt.applySqueezeLimit(ctx, "web", 200*mib, policy, now); !errors.As(err, &refused) {
		t.Fatalf("apply with no history = %v, want a refusal", err)
	}

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "cache", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	var samples []telemetry.Sample
	for i := range 150 {
		for _, id := range []string{"service:web", "service:cache"} {
			samples = append(samples, telemetry.Sample{
				ResourceID: id, Metric: appsleep.MetricUsageMemory,
				Timestamp: now.Add(-time.Duration(i) * time.Minute), Value: float64(200 * mib),
			})
		}
	}
	if err := tdb.WriteSamples(ctx, samples); err != nil {
		t.Fatal(err)
	}

	oom := func(at time.Time) {
		t.Helper()
		if err := db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: "web", Container: "web", At: at, OOMKilled: true}, 10); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := rt.applySqueezeLimit(ctx, "web", 200*mib, policy, now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := memory(); got != 250*mib {
		t.Fatalf("applied limit = %d, want %d", got, 250*mib)
	}
	listed, err := rt.squeezeReportFor(ctx, func(string) bool { return true }, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(listed.Skipped, func(s squeeze.Skip) bool {
		return s.App == "web" && s.Applied != nil && s.Applied.PreviousMemoryBytes == 1024*mib && s.Applied.MemoryBytes == 250*mib
	}) {
		t.Fatalf("report does not list the applied limit: %+v", listed.Skipped)
	}
	if _, _, _, err := rt.applySqueezeLimit(ctx, "web", 100*mib, policy, now); !errors.As(err, &refused) {
		t.Fatalf("second apply = %v, want a refusal", err)
	}
	if _, _, _, err := rt.revertSqueezeLimit(ctx, "web"); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if got := memory(); got != 1024*mib {
		t.Fatalf("reverted limit = %d, want %d", got, 1024*mib)
	}

	if _, _, _, err := rt.applySqueezeLimit(ctx, "web", 200*mib, policy, now); err != nil {
		t.Fatalf("apply again: %v", err)
	}
	if err := rt.squeezeRevertOnOOM(ctx, now.Add(time.Minute)); err != nil || memory() != 250*mib {
		t.Fatalf("pass with no OOM: err %v, limit %d", err, memory())
	}
	oom(now.Add(time.Second))
	if err := rt.squeezeRevertOnOOM(ctx, now.Add(time.Minute)); err != nil {
		t.Fatalf("revert on OOM: %v", err)
	}
	if got := memory(); got != 1024*mib {
		t.Fatalf("limit after OOM = %d, want %d", got, 1024*mib)
	}
	if _, _, _, err := rt.applySqueezeLimit(ctx, "web", 200*mib, policy, now.Add(time.Minute)); !errors.As(err, &refused) {
		t.Fatalf("apply after OOM = %v, want a refusal", err)
	}

	// No previous limit: Docker cannot remove one in place, so the container is recreated.
	if _, _, _, err := rt.applySqueezeLimit(ctx, "cache", 200*mib, policy, now); err != nil {
		t.Fatalf("apply without a limit: %v", err)
	}
	before, err := db.GetDesiredService(ctx, "cache")
	if err != nil {
		t.Fatal(err)
	}
	res, _, _, err := rt.revertSqueezeLimit(ctx, "cache")
	if err != nil || res.AppliedLive {
		t.Fatalf("revert to no limit: err %v, applied live %v", err, res.AppliedLive)
	}
	after, err := db.GetDesiredService(ctx, "cache")
	if err != nil {
		t.Fatal(err)
	}
	if after.RestartNonce == before.RestartNonce || advisorLimitsOf(*after).MemoryBytes != 0 {
		t.Fatalf("after revert: nonce %q, limit %d, want a new nonce and no limit", after.RestartNonce, advisorLimitsOf(*after).MemoryBytes)
	}
}
