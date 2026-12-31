package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestMetricMarkersSpanSeveralPages(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	inside := deployAttemptWalkPage + 5
	for i := range inside + 3 {
		at := now.Add(-time.Duration(i+1) * time.Minute)
		if i >= inside {
			at = now.Add(-time.Duration(i+1) * time.Hour)
		}
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		a := store.DeployAttempt{ID: id, ServiceName: "web", Image: "img:1", Source: store.DeployAttemptSourceManual, Status: store.DeployAttemptStatusSucceeded, StartedAt: at, Sequence: int64(i + 1)}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	got := rt.metricMarkers(ctx, "web", now.Add(-time.Hour), now)
	if len(got) != inside {
		t.Fatalf("markers = %d, want %d", len(got), inside)
	}
	if !got[0].At.Before(got[len(got)-1].At) {
		t.Errorf("markers not oldest first: %v .. %v", got[0].At, got[len(got)-1].At)
	}
}
