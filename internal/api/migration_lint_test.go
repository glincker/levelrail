package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleLintMigration(t *testing.T) {
	rt, _ := newTestRouter(t)
	tests := []struct {
		name, body string
		status     int
		want       string
	}{
		{"findings", `{"sql":"drop table a"}`, http.StatusOK, `"kind":"drop_table"`},
		{"clean", `{"sql":"select 1"}`, http.StatusOK, `"findings":[]`},
		{"empty", `{"sql":"  "}`, http.StatusBadRequest, "sql is required"},
		{"dialect", `{"sql":"select 1","dialect":"x"}`, http.StatusBadRequest, "dialect must be"},
		{"too large", `{"sql":"` + strings.Repeat("a", runtimesettings.LimitDefault(runtimesettings.KeyMigrationLintMaxBytes)+1) + `"}`, http.StatusRequestEntityTooLarge, "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			rt.handleLintMigration(w, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(tt.body)))
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
				t.Fatalf("status %d body %.300s", w.Code, w.Body.String())
			}
		})
	}
}

func TestMigrationLintPerCallerLimit(t *testing.T) {
	rt, _ := newTestRouter(t)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/", strings.NewReader(`{"sql":"select 1"}`))
	for range runtimesettings.LimitDefault(runtimesettings.KeyMigrationLintConcurrency) {
		release, ok := migrationLintSlots.acquire(rt.lintCallerKey(req), runtimesettings.LimitDefault(runtimesettings.KeyMigrationLintConcurrency))
		if !ok {
			t.Fatal("slot refused early")
		}
		defer release()
	}
	w := httptest.NewRecorder()
	rt.handleLintMigration(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d", w.Code)
	}
}

func TestMigrationLintDeployModes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	hooks := &store.ServiceHooks{PreDeploy: `psql -c "truncate a"`}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Hooks: hooks}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "da_old", ServiceName: "web", Image: "img:v1", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("attempt: %v", err)
	}
	do := func(method, url, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, url, body))
		return rec
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"img:v3"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("warn deploy = %d %s", rec.Code, rec.Body.String())
	}
	attempts, err := db.ListDeployAttempts(ctx, "web")
	if err != nil || len(attempts) == 0 || !strings.Contains(attempts[0].Reason, "migration check") {
		t.Fatalf("warn note missing: %+v %v", attempts, err)
	}
	if rec := do(http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeyMigrationLintMode, `{"value":"block"}`); rec.Code != http.StatusOK {
		t.Fatalf("set block = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"img:v4"}`); rec.Code != http.StatusConflict {
		t.Fatalf("block deploy = %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"img:v1","rollback":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("block rollback = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMigrationLintQueuedDeployKeepsWarning(t *testing.T) {
	rt, db, cookie := seedOfflineNodeApp(t)
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.Hooks = &store.ServiceHooks{PreDeploy: `psql -c "truncate a"`}
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"levelrail/web:2","queue_while_offline":true}`))
	attempts, err := db.ListDeployAttempts(ctx, "web")
	if err != nil || len(attempts) != 1 || !strings.Contains(attempts[0].Reason, "migration check") {
		t.Fatalf("status %d attempts %+v err %v", rec.Code, attempts, err)
	}
}
