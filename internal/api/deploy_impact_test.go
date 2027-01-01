package api

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHandleGetDeployImpact(t *testing.T) {
	rt, db, tdb, cookie := investigateFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	cutover := now.Add(-time.Hour)
	for _, a := range []struct {
		id, image string
		done      time.Time
	}{{"dep-old", "img:1", cutover.Add(-time.Hour)}, {"dep-new", "img:2", cutover}} {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: a.id, ServiceName: "web", Image: a.image,
			Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusRunning,
			StartedAt: a.done.Add(-time.Minute)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, a.id, store.DeployAttemptStatusSucceeded, a.done, ""); err != nil {
			t.Fatal(err)
		}
	}
	var samples []telemetry.Sample
	for _, p := range []struct {
		offset time.Duration
		cpu    float64
	}{{-5 * time.Minute, 10}, {5 * time.Minute, 60}} {
		samples = append(samples, telemetry.Sample{ResourceID: "service:web", Metric: metricCPU, Timestamp: cutover.Add(p.offset), Value: p.cpu})
	}
	if err := tdb.WriteSamples(ctx, samples); err != nil {
		t.Fatal(err)
	}

	var got deployImpactResource
	getObs(t, rt, cookie, "/api/v1/apps/web/deploys/dep-new/impact", &got)
	if got.Verdict != impactVerdictWorse || !slices.Equal(got.Reasons, []string{impactReasonCPU}) ||
		got.RollbackDeployID != "dep-old" || !got.Complete {
		t.Fatalf("impact = %+v", got)
	}
	if got.After == nil || got.After.Requests != nil || got.After.MemoryBytes != nil {
		t.Errorf("unmeasured values must be null, got %+v", got.After)
	}

	var old deployImpactResource
	getObs(t, rt, cookie, "/api/v1/apps/web/deploys/dep-old/impact", &old)
	if old.Verdict != impactVerdictNoData || old.RollbackDeployID != "" {
		t.Errorf("older deploy = %+v", old)
	}
}

func TestJudgeImpact(t *testing.T) {
	limits := deployImpactLimits{ratioPercent: 150, minRequests: 100, minErrorPoints: 2,
		minLatency: 200 * time.Millisecond, minCPUPoints: 10, minMemoryMiB: 64}
	side := func(requests int64, errRate, p95 float64) deployImpactSide {
		return deployImpactSide{Requests: &requests, ErrorRate5xx: &errRate, P95Ms: &p95}
	}
	for _, tc := range []struct {
		name          string
		before, after deployImpactSide
		verdict       string
		reasons       []string
	}{
		{"errors and latency", side(500, 0, 100), side(500, 0.05, 400), impactVerdictWorse, []string{impactReasonErrors, impactReasonLatency}},
		{"small change", side(500, 0, 100), side(500, 0.01, 150), impactVerdictOK, []string{}},
		{"too few requests", side(5, 0, 100), side(500, 1, 900), impactVerdictNoData, []string{}},
	} {
		verdict, reasons := judgeImpact(tc.before, tc.after, limits, 200)
		if verdict != tc.verdict || !slices.Equal(reasons, tc.reasons) {
			t.Errorf("%s = %s %v", tc.name, verdict, reasons)
		}
	}
}
