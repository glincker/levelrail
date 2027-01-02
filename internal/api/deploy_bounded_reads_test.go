package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// unpagedAttempts hides the paged reads, so the full history path answers.
type unpagedAttempts struct{ DeployAttemptStore }

func TestGetDeployReadsStayBounded(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	const n = 200
	seedDeployHistory(t, db, "web", n)
	get := func(id string) string {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/"+id, ""))
		// Each request gets its own request_id, so it is left out of the comparison.
		return fmt.Sprintf("%d %s", rec.Code, requestIDField.ReplaceAllString(rec.Body.String(), ""))
	}
	// latest, a middle id, the queued one, a rerun and an unknown id.
	for _, id := range []string{latestDeployID, "dep_0100", fmt.Sprintf("dep_%04d", n-2), "dep_0198", "dep_0187", "dep_none"} {
		rt.deployAttempts = unpagedAttempts{db}
		want := get(id)
		counter := &countingAttempts{DB: db}
		rt.deployAttempts = counter
		if got := get(id); got != want {
			t.Errorf("%s: got %s want %s", id, got, want)
		}
		if counter.full.Load() != 0 || counter.rows.Load() >= n/2 {
			t.Errorf("%s: full=%d rows=%d", id, counter.full.Load(), counter.rows.Load())
		}
	}
}

func TestSmallDeployLookupsStopEarly(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	n := 2 * deployAttemptWalkPage
	for i := range n {
		a := store.DeployAttempt{
			ID: fmt.Sprintf("dep_%04d", i), ServiceName: "web", Image: "img:1", Source: store.DeployAttemptSourceImage,
			Status: store.DeployAttemptStatusFailed, StartedAt: base.Add(time.Duration(i) * time.Second),
		}
		if i == 0 {
			a.Status, a.CommitSHA = store.DeployAttemptStatusSucceeded, "abc"
			a.Snapshot = store.DeployAttemptSnapshot{Port: 3000}
		}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	counter := &countingAttempts{DB: db}
	rt.deployAttempts = counter

	if got, want := rt.currentDeployID(ctx, "web", time.Now()), fmt.Sprintf("dep_%04d", n-1); got != want {
		t.Fatalf("current deploy = %q want %q", got, want)
	}
	if got, err := rt.commitDeployState(ctx, "web", "abc"); err != nil || got != "deployed" {
		t.Fatalf("duplicate older than a page = %q", got)
	}
	good, ok := rt.lastGoodAttempt(ctx, store.DeployAttempt{ID: "cur", ServiceName: "web", StartedAt: time.Now()})
	if !ok || good.ID != "dep_0000" || good.Snapshot.Port != 3000 {
		t.Fatalf("last good = %+v, %v", good, ok)
	}
	if counter.full.Load() != 0 {
		t.Fatalf("full history reads = %d", counter.full.Load())
	}
}
