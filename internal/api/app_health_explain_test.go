package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHandleGetAppHealthExplain_NotFound(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/missing/health-explain", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHandleGetAppHealthExplain_FailedDeploySuggestsRollback(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "api", Image: "img:v2", Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []store.DeployAttempt{
		{ID: "att_1", ServiceName: "api", Image: "img:v1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-2 * time.Minute)},
		{ID: "att_2", ServiceName: "api", Image: "img:v2", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusFailed, StartedAt: time.Now().Add(-time.Minute)},
	} {
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/api/health-explain", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got appHealthExplainResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.State != healthExplainFailing || got.NextStep.Kind != nextStepRollback {
		t.Fatalf("state=%q next=%q, want failing/rollback", got.State, got.NextStep.Kind)
	}
}

func TestHandleGetAppHealthExplain_MissingFileRequests(t *testing.T) {
	t.Parallel()
	const missing = `2026/12/24 01:02:03 [error] 29#29: *1 open() "/usr/share/nginx/html/nope" failed (2: No such file or directory), client: 10.0.0.1, server: localhost, request: "GET /nope HTTP/1.1", host: "x.test"`
	const noIndex = `2026/12/24 01:02:03 [error] 29#29: *2 "/usr/share/nginx/html/a/index.html" is not found (2: No such file or directory), client: 10.0.0.1, server: localhost, request: "GET /a/ HTTP/1.1", host: "x.test"`
	const upstream = `2026/12/24 01:02:03 [error] 29#29: *3 connect() failed (111: Connection refused) while connecting to upstream, client: 10.0.0.1, server: localhost, request: "GET / HTTP/1.1"`
	for name, tc := range map[string]struct {
		lines []string
		state string
		log   string
	}{
		"one missing file":              {[]string{missing}, healthExplainHealthy, ""},
		"missing files under the limit": {[]string{missing, noIndex}, healthExplainHealthy, ""},
		"missing files at the limit":    {[]string{missing, noIndex, missing}, healthExplainDegraded, "No such file"},
		"a real error behind a 404":     {[]string{upstream, missing}, healthExplainDegraded, "Connection refused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rt, db, tdb := newTestRouterWithTelemetry(t)
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "site", Image: "nginx", Replicas: 1}); err != nil {
				t.Fatal(err)
			}
			if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyHealthMissingFileErrors, json.RawMessage("3"), "test"); err != nil {
				t.Fatal(err)
			}
			var batch []telemetry.LogEntry
			for i, l := range tc.lines {
				batch = append(batch, telemetry.LogEntry{ResourceID: "service:site", Stream: "stderr", Timestamp: time.Now().Add(time.Duration(i-10) * time.Second), Message: l})
			}
			if err := tdb.WriteLogBatch(ctx, batch); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/site/health-explain", ""))
			var got appHealthExplainResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.State != tc.state || !strings.Contains(got.LogError, tc.log) || (tc.log == "") != (got.LogError == "") {
				t.Fatalf("state = %q, log = %q, want %q with %q", got.State, got.LogError, tc.state, tc.log)
			}
		})
	}
}
