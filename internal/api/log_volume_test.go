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

func TestHandleLogVolume_CountsByLevelWithFilters(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	err := tdb.WriteLogBatch(context.Background(), []telemetry.LogEntry{
		{ResourceID: "service:web", Stream: "stdout", Timestamp: now.Add(-30 * time.Minute), Message: "ERROR boom"},
		{ResourceID: "service:web", Stream: "stdout", Timestamp: now.Add(-time.Minute), Message: "INFO boom"},
		{ResourceID: "service:api", Stream: "stdout", Timestamp: now.Add(-time.Minute), Message: "ERROR other app"},
	})
	if err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	rec := httptest.NewRecorder()
	url := "/api/v1/logs/volume?app=web&from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Format(time.RFC3339)
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, url, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got logVolumeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	levels := map[string]int{}
	for _, b := range got.Buckets {
		for l, n := range b.Levels {
			levels[l] += n
		}
	}
	if got.Total != 2 || levels["error"] != 1 || levels["info"] != 1 {
		t.Errorf("total=%d levels=%v, want 2 with one error and one info", got.Total, levels)
	}
	if len(got.Buckets) > 120 || got.BucketSeconds != 30 {
		t.Errorf("buckets=%d step=%ds, want at most 120 of 30s", len(got.Buckets), got.BucketSeconds)
	}
}
