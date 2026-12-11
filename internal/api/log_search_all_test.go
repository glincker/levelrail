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

func TestHandleSearchAllLogs_MergesAppsNewestFirst(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:1", Port: 3000}); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	err := tdb.WriteLogBatch(context.Background(), []telemetry.LogEntry{
		{ResourceID: "service:web", Stream: "stdout", Timestamp: now.Add(-2 * time.Minute), Message: "boom in web"},
		{ResourceID: "service:api", Stream: "stdout", Timestamp: now.Add(-time.Minute), Message: "boom in api"},
		{ResourceID: "service:api", Stream: "stdout", Timestamp: now, Message: "all quiet"},
	})
	if err != nil {
		t.Fatalf("seed logs: %v", err)
	}

	rec := httptest.NewRecorder()
	url := "/api/v1/logs/search?q=boom&from=" + now.Add(-time.Hour).Format(time.RFC3339) + "&to=" + now.Add(time.Minute).Format(time.RFC3339)
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, url, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Entries) != 2 || got.Entries[0].App != "api" || got.Entries[1].App != "web" {
		t.Fatalf("entries = %+v, want api then web", got.Entries)
	}
	if got.AppsSearched != 2 || got.Truncated {
		t.Errorf("searched=%d truncated=%v", got.AppsSearched, got.Truncated)
	}
}

func TestHandleSearchAllLogs_SkipsAppsTheTokenCannotRead(t *testing.T) {
	rt, db, tdb := newTestRouterWithTelemetry(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	for _, n := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := tdb.WriteLogBatch(ctx, []telemetry.LogEntry{{ResourceID: "service:" + n, Stream: "stdout", Timestamp: now, Message: "hello " + n}}); err != nil {
			t.Fatal(err)
		}
	}
	tok := seedMatrixToken(t, db, "scoped-tok", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-api", "Deny", "*", "app:api", store.PrincipalTypeToken, "scoped-tok")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs/search?from="+now.Add(-time.Hour).Format(time.RFC3339)+"&to="+now.Add(time.Minute).Format(time.RFC3339), nil)
	bearer(tok)(req)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got allLogsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0].App != "web" || got.AppsSearched != 1 {
		t.Fatalf("scoped token sees %+v, want only web", got)
	}
}
