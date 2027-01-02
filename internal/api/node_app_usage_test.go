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

func TestNodeAppUsageRanksAppsOnThisServer(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, s := range []store.DesiredService{
		{Name: "small", Image: "i:1", Port: 3000},
		{Name: "big", Image: "i:1", Port: 3001, Resources: &store.ServiceResources{MemoryBytes: 512}},
		{Name: "quiet", Image: "i:1", Port: 3002},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	at := time.Now().Add(-5 * time.Minute)
	if err := tdb.WriteSamples(ctx, []telemetry.Sample{
		{ResourceID: "service:small", Metric: telemetry.MetricMemoryUsageBytes, Value: 10, Timestamp: at},
		{ResourceID: "service:big", Metric: telemetry.MetricMemoryUsageBytes, Value: 300, Timestamp: at},
		{ResourceID: "service:big", Metric: telemetry.MetricCPUPercent, Value: 40, Timestamp: at},
	}); err != nil {
		t.Fatalf("samples: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/local/app-usage?range=1h", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	var got NodeAppUsageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 2 || got.Apps[0].App != "big" || got.Apps[1].App != "small" {
		t.Fatalf("apps = %+v, want big then small", got.Apps)
	}
	if a := got.Apps[0]; a.MemoryBytes != 300 || a.CPUPercent != 40 || a.MemoryLimitBytes != 512 {
		t.Errorf("big = %+v", a)
	}
}
