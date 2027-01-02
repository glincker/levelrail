package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestFleetHealthBuckets(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return since.Add(time.Duration(h) * time.Hour) }
	got := fleetHealthBuckets(since, time.Hour, 5, at(1), []fleetHealthSpan{
		{from: at(2), to: at(2), status: fleetHealthDegraded},
		{from: at(3), to: at(4), status: fleetHealthDown},
		{from: at(3), to: at(3), status: fleetHealthDegraded},
	})
	want := []string{fleetHealthUnknown, fleetHealthUp, fleetHealthDegraded, fleetHealthDown, fleetHealthUp}
	if !slices.Equal(got, want) {
		t.Errorf("buckets = %v, want %v", got, want)
	}
}

func TestHandleFleetHealth(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_web", ServiceName: "web", Image: "img:1", Status: store.DeployAttemptStatusSucceeded, StartedAt: now.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatalf("seed deploy: %v", err)
	}
	if err := db.AddAppEvent(ctx, store.AppEvent{AppName: "web", Kind: store.AppEventRestart, CreatedAt: now.Add(-time.Minute)}); err != nil {
		t.Fatalf("seed restart: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/fleet/health", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got fleetHealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Apps) != 1 || len(got.Apps[0].Buckets) != 48 {
		t.Fatalf("apps = %+v", got.Apps)
	}
	app := got.Apps[0]
	if app.Buckets[0] != fleetHealthUnknown || app.Buckets[47] != fleetHealthDegraded {
		t.Errorf("buckets = %v", app.Buckets)
	}
	if len(app.Markers) != 1 || app.Markers[0].Kind != fleetMarkerDeploy || app.Markers[0].ID != "dep_web" {
		t.Errorf("markers = %+v", app.Markers)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/fleet/health?window=1y", ""))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("window=1y status = %d, want 400", rec.Code)
	}
}
