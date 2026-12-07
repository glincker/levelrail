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

// windowTelemetry serves evenly spaced samples across whatever window is asked for.
type windowTelemetry struct {
	TelemetryQuerier
	values map[string]float64
}

func (w windowTelemetry) QueryMetrics(_ context.Context, _, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	v, ok := w.values[metric]
	if !ok {
		return nil, nil
	}
	var out []telemetry.Sample
	step := to.Sub(from) / 100
	for at := from; !at.After(to); at = at.Add(step) {
		out = append(out, telemetry.Sample{Timestamp: at, Metric: metric, Value: v})
	}
	return out, nil
}

func TestSleepSuggestionRule(t *testing.T) {
	const mib = float64(1 << 20)
	tests := []struct {
		name   string
		image  string
		domain []string
		values map[string]float64
		want   bool
	}{
		{"idle routed app", "nginx:1", []string{"web.example.com"}, map[string]float64{"memory_usage_bytes": 64 * mib}, true},
		{"has requests", "nginx:1", []string{"web.example.com"}, map[string]float64{"memory_usage_bytes": 64 * mib, telemetry.MetricHTTPRequests: 1}, false},
		{"no domain", "nginx:1", nil, map[string]float64{"memory_usage_bytes": 64 * mib}, false},
		{"database image", "postgres:16", []string{"web.example.com"}, map[string]float64{"memory_usage_bytes": 64 * mib}, false},
		{"no samples", "nginx:1", []string{"web.example.com"}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
			rt.telemetry = windowTelemetry{values: tc.values}
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: tc.image, Port: 80, Domains: tc.domain}); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/sleep?include=suggestion", nil)
			req.SetPathValue("name", "web")
			rec := httptest.NewRecorder()
			rt.handleGetAppSleep(rec, req)
			res := decodeSleep(t, rec)
			if got := res.Suggestion != nil; got != tc.want {
				t.Fatalf("suggestion = %+v, want %v", res.Suggestion, tc.want)
			}
		})
	}
}

func TestSleepNowRecordsMeasuredUse(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	rt.telemetry = windowTelemetry{values: map[string]float64{"memory_usage_bytes": 2048, "cpu_percent": 3}}
	ctx := context.Background()
	if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/sleep/now", nil)
	req.SetPathValue("name", "web")
	rec := httptest.NewRecorder()
	rt.handleSleepAppNow(rec, req)
	res := decodeSleep(t, rec)
	if res.MeasuredMemoryBytes == nil || *res.MeasuredMemoryBytes != 2048 {
		t.Fatalf("measured = %v, want 2048", res.MeasuredMemoryBytes)
	}
	if res.EstimatedMemoryFreedBytes == nil || *res.EstimatedMemoryFreedBytes != 2048 {
		t.Fatalf("deprecated field = %v, want 2048", res.EstimatedMemoryFreedBytes)
	}
	events, err := db.ListSleepEvents(ctx, "web", time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Kind == store.SleepEventSlept {
			if e.CPUPercent == nil || *e.CPUPercent != 3 {
				t.Fatalf("cpu = %v, want 3", e.CPUPercent)
			}
			return
		}
	}
	t.Fatalf("no slept event in %+v", events)
}

func decodeSleep(t *testing.T, rec *httptest.ResponseRecorder) appSleepResource {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d %s", rec.Code, rec.Body)
	}
	var res appSleepResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res
}
