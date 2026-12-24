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

func TestHandleQueryMetrics_ByReplica(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:1", Port: 3000, Replicas: 2}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	at := time.Now().Add(-time.Minute)
	if err := tdb.WriteSamples(context.Background(), []telemetry.Sample{
		{ResourceID: "service:web", Metric: "cpu_percent", Timestamp: at, Value: 57},
		{ResourceID: "service:web", Metric: telemetry.ReplicaMetric("cpu_percent", 0), Timestamp: at, Value: 95},
		{ResourceID: "service:web", Metric: telemetry.ReplicaMetric("cpu_percent", 1), Timestamp: at, Value: 20},
	}); err != nil {
		t.Fatalf("seed samples: %v", err)
	}
	get := func(query string) (int, metricsResponse) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/metrics?"+query, ""))
		var got metricsResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}

	code, got := get("metric=cpu_percent&by=replica")
	if code != http.StatusOK || len(got.Replicas) != 2 || got.Replicas[0].Points[0].Value != 95 || got.Replicas[1].Replica != 1 {
		t.Fatalf("by=replica = %d %+v", code, got.Replicas)
	}
	if _, plain := get("metric=cpu_percent"); len(plain.Replicas) != 0 {
		t.Errorf("replicas without by=replica = %+v", plain.Replicas)
	}
	if code, _ := get("metric=network_rx_bytes&by=replica"); code != http.StatusBadRequest {
		t.Errorf("unsupported metric status = %d, want 400", code)
	}
}
