package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHandleQuietApps(t *testing.T) {
	t.Parallel()
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, s := range []store.DesiredService{
		{Name: "idle", Image: "img:1", Port: 3000, Domains: []string{"idle.example.com"}},
		{Name: "busy", Image: "img:1", Port: 3000, Domains: []string{"busy.example.com"}},
		{Name: "fresh", Image: "img:1", Port: 3000, Domains: []string{"fresh.example.com"}},
		{Name: "worker", Image: "img:1", Port: 3000},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatalf("seed %s: %v", s.Name, err)
		}
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_fresh", ServiceName: "fresh", Image: "img:1", Status: store.DeployAttemptStatusSucceeded, StartedAt: now,
	}); err != nil {
		t.Fatalf("seed deploy: %v", err)
	}
	if err := tdb.WriteSamples(ctx, []telemetry.Sample{
		{ResourceID: "service:busy", Metric: telemetry.MetricHTTPRequests, Timestamp: now.Add(-time.Minute), Value: 5},
	}); err != nil {
		t.Fatalf("seed traffic: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps-quiet?days=7", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got quietAppsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	status := map[string]string{}
	for _, a := range got.Apps {
		status[a.Name] = a.Status
	}
	want := map[string]string{"idle": quietStatusQuiet, "worker": quietStatusUnknown}
	if len(status) != len(want) || status["idle"] != want["idle"] || status["worker"] != want["worker"] {
		t.Errorf("apps = %v, want %v", status, want)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps-quiet?days=0", ""))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("days=0 status = %d, want 400", rec.Code)
	}
}
