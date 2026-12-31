package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestDeployLogSearchScopesToAppAndMasks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	tel, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	rt := NewRouter(nil, testBrand(), db, WithDeployLogQuerier(tel))
	cookie := loginTestSession(t, rt, db)

	const secret = "s3cr3t-value-123456"
	now := time.Now()
	for _, app := range []struct{ name, id string }{{"web", "dep_web"}, {"worker", "dep_worker"}} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app.name, Image: "i:1", Port: 3000, Env: map[string]string{"API_TOKEN": secret}}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: app.id, ServiceName: app.name, Image: "i:1", Status: store.DeployAttemptStatusFailed, StartedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := tel.WriteDeployLogBatch(ctx, []telemetry.DeployLogEntry{{AttemptID: app.id, Stream: "stderr", Timestamp: now, Message: "boom in " + app.name + " token " + secret}}); err != nil {
			t.Fatal(err)
		}
	}

	search := func(q string) (deployLogSearchResponse, string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploy-log-search?q="+q, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body)
		}
		body := rec.Body.String()
		var out deployLogSearchResponse
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out, body
	}
	got, body := search("boom")
	if len(got.Matches) != 1 || got.Matches[0].DeployID != "dep_web" || strings.Contains(body, "worker") || strings.Contains(body, secret) {
		t.Fatalf("matches: %s", body)
	}
	if got, _ := search(secret[:8]); len(got.Matches) != 0 {
		t.Fatalf("masked value found: %+v", got.Matches)
	}
}
