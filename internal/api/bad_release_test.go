package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/badrelease"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestLiveReleases(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(id, image, source, status string, hour int) store.DeployAttempt {
		return store.DeployAttempt{ID: id, Image: image, Source: source, Status: status, StartedAt: base.Add(time.Duration(hour) * time.Hour)}
	}
	ok, failed := store.DeployAttemptStatusSucceeded, store.DeployAttemptStatusFailed
	got := liveReleases([]store.DeployAttempt{
		at("e", "v2", store.DeployAttemptSourceStop, ok, 5),
		at("d", "v2", store.DeployAttemptSourceRestart, ok, 4),
		at("c", "v3", store.DeployAttemptSourceManual, failed, 3),
		at("b", "v2", store.DeployAttemptSourceManual, ok, 2),
		at("a", "v1", store.DeployAttemptSourceManual, ok, 0),
	}, base.Add(10*time.Hour), nil)
	if len(got) != 2 || got[0].release.DeployID != "a" || got[1].release.DeployID != "b" {
		t.Fatalf("releases = %+v", got)
	}
	if got[1].release.Live || !got[1].release.To.Equal(base.Add(5*time.Hour)) || len(got[1].attempts) != 2 {
		t.Errorf("second window = %+v attempts %v", got[1].release, got[1].attempts)
	}
}

func TestLiveReleasesKeepsAWatchFailedRelease(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	got := liveReleases([]store.DeployAttempt{
		{ID: "b", Image: "v2", Status: store.DeployAttemptStatusFailed, RolloutState: store.RolloutStateFailed, StartedAt: base.Add(time.Hour)},
		{ID: "a", Image: "v1", Status: store.DeployAttemptStatusSucceeded, StartedAt: base},
	}, base.Add(2*time.Hour), map[string]bool{"b": true})
	if len(got) != 2 || got[1].release.DeployID != "b" || !got[1].release.Live {
		t.Fatalf("releases = %+v", got)
	}
}

func TestHandleFindBadRelease(t *testing.T) {
	rt, db, tdb, cookie := investigateFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	for _, a := range []struct {
		id, image string
		ago       time.Duration
	}{{"dep-good", "img:1", 6 * time.Hour}, {"dep-bad", "img:2", 3 * time.Hour}} {
		done := now.Add(-a.ago)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: a.id, ServiceName: "web", Image: a.image,
			Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusSucceeded, StartedAt: done, FinishedAt: &done}); err != nil {
			t.Fatal(err)
		}
	}
	var samples []telemetry.Sample
	for m := 355; m > 0; m -= 5 {
		samples = append(samples, telemetry.Sample{ResourceID: "service:web", Metric: metricCPU, Timestamp: now.Add(-time.Duration(m) * time.Minute), Value: 1})
	}
	if err := tdb.WriteSamples(ctx, samples); err != nil {
		t.Fatal(err)
	}
	for _, m := range []int{150, 100, 50} {
		if err := tdb.RecordContainerRestart(ctx, "web", now.Add(-time.Duration(m)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	var got badrelease.Report
	getObs(t, rt, cookie, "/api/v1/apps/web/bad-release", &got)
	if got.Status != badrelease.StatusFound || got.FirstBadDeployID != "dep-bad" ||
		got.RollbackCandidate == nil || got.RollbackCandidate.DeployID != "dep-good" {
		t.Fatalf("report = %+v", got)
	}
	if got.Releases[0].Signals.Traffic != nil || got.Releases[0].Signals.NewErrorGroups != nil {
		t.Errorf("signals with nothing stored must be absent, got %+v", got.Releases[0].Signals)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/nope/bad-release", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown app = %d", rec.Code)
	}
}

func TestFailedDeploysCountOnTheReleaseThatTookTraffic(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	failed := store.DeployAttemptStatusFailed
	attempts := []store.DeployAttempt{
		{ID: "watch", Status: failed, StartedAt: base.Add(2 * time.Hour)},
		{ID: "build", Status: failed, StartedAt: base.Add(3 * time.Hour)},
	}
	tripped := map[string]bool{"watch": true}
	prev := badrelease.Release{DeployID: "a", From: base, To: base.Add(4 * time.Hour)}
	own := badrelease.Release{DeployID: "watch", From: base.Add(2 * time.Hour), To: base.Add(5 * time.Hour)}
	if got := failedDeploysIn(attempts, tripped, prev); got != 1 {
		t.Errorf("previous release = %d, want 1 (only the build that never took traffic)", got)
	}
	if got := failedDeploysIn(attempts, tripped, own); got != 2 {
		t.Errorf("tripped release = %d, want 2 (itself and the build in its window)", got)
	}
}
