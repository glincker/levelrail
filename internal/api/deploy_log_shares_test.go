package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeployLogShareLifecycle(t *testing.T) {
	db := openTestDB(t)
	logs := &fakeDeployLogQuerier{entries: map[string][]sseTestEntry{
		"dep_done": {{Message: "start", Stream: "stdout"}, {Message: "token env-val-12345 leaked", Stream: "stderr"}, {Message: "colour env-val\x1b[31m-12345", Stream: "stdout"}},
	}}
	rt := NewRouter(discardLogger(), testBrand(), db, WithDeployLogQuerier(logs))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Env: map[string]string{"API_KEY": "env-val-12345"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "worker", Image: "levelrail/worker:1", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	for id, app := range map[string]string{"dep_done": "web", "dep_other": "worker"} {
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: app, Image: "i:1", Status: store.DeployAttemptStatusRunning, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
			t.Fatal(err)
		}
	}
	do := func(method, target, body string, authed bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		if authed {
			rt.Handler().ServeHTTP(w, authedRequest(t, cookie, method, target, body))
		} else {
			rt.Handler().ServeHTTP(w, httptest.NewRequest(method, target, nil))
		}
		return w
	}

	if w := do(http.MethodGet, deployLogShareHookPrefix+"anything", "", false); w.Code != http.StatusNotFound {
		t.Fatalf("setting off: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/v1/apps/web/deploys/dep_done/share", `{"ttl":"1h"}`, true); w.Code != http.StatusForbidden {
		t.Fatalf("create with setting off: %d", w.Code)
	}

	t.Setenv("APP_SHARING_DEPLOY_LOGS_ENABLED", "true")
	if w := do(http.MethodPost, "/api/v1/apps/web/deploys/dep_done/share", `{"ttl":"48h"}`, true); w.Code != http.StatusBadRequest {
		t.Fatalf("ttl above max: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/v1/apps/web/deploys/dep_other/share", `{"ttl":"1h"}`, true); w.Code != http.StatusNotFound {
		t.Fatalf("other app's deploy: %d", w.Code)
	}
	w := do(http.MethodPost, "/api/v1/apps/web/deploys/dep_done/share", `{"ttl":"2h"}`, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	var made deployLogShareCreated
	if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}

	view := do(http.MethodGet, made.Path, "", false)
	if view.Code != http.StatusOK {
		t.Fatalf("view: %d %s", view.Code, view.Body)
	}
	if body := view.Body.String(); !strings.Contains(body, "start") || strings.Contains(body, "env-val-12345") || strings.Contains(body, "-12345") {
		t.Fatalf("log not masked: %s", body)
	}
	if view.Header().Get("Cache-Control") != "no-store" || !strings.Contains(view.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("headers: %v", view.Header())
	}
	do(http.MethodGet, made.Path, "", false)

	if w := do(http.MethodGet, deployLogShareHookPrefix+"wrong-token", "", false); w.Code != http.StatusNotFound {
		t.Fatalf("wrong token: %d", w.Code)
	}
	if err := db.CreateDeployLogShare(ctx, store.DeployLogShare{ID: "dls_old", TokenHash: deployLogShareHash("old-tok"), AppName: "web", DeployID: "dep_done",
		CreatedBy: "u", CreatedAt: time.Now().Add(-2 * time.Hour), ExpiresAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if w := do(http.MethodGet, deployLogShareHookPrefix+"old-tok", "", false); w.Code != http.StatusNotFound {
		t.Fatalf("expired: %d", w.Code)
	}

	worker, err := db.GetDesiredService(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateDeployLogShare(ctx, store.DeployLogShare{ID: "dls_wk", TokenHash: deployLogShareHash("wk-tok"), AppName: "worker", AppIncarnation: worker.Incarnation,
		DeployID: "dep_other", CreatedBy: "u", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if w := do(http.MethodGet, deployLogShareHookPrefix+"wk-tok", "", false); w.Code != http.StatusOK {
		t.Fatalf("before recreate: %d", w.Code)
	}
	if err := db.DeleteDesiredService(ctx, "worker"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "worker", Image: "levelrail/worker:1", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	if w := do(http.MethodGet, deployLogShareHookPrefix+"wk-tok", "", false); w.Code != http.StatusNotFound {
		t.Fatalf("re-created app revived an old link: %d", w.Code)
	}

	list := do(http.MethodGet, "/api/v1/apps/web/deploy-log-shares", "", true)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), made.ID) || strings.Contains(list.Body.String(), made.Path) {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	if w := do(http.MethodDelete, "/api/v1/apps/web/deploy-log-shares/"+made.ID, "", true); w.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", w.Code)
	}
	if w := do(http.MethodGet, made.Path, "", false); w.Code != http.StatusNotFound {
		t.Fatalf("revoked: %d", w.Code)
	}

	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Action]++
		if strings.Contains(e.Detail+e.Path, deployLogShareHookPrefix) {
			t.Fatalf("link in audit row: %+v", e)
		}
	}
	if counts[AuditActionDeployLogShareCreate] != 1 || counts[AuditActionDeployLogShareRevoke] != 1 || counts[AuditActionDeployLogShareView] != 2 {
		t.Fatalf("audit counts (two views of one link coalesce, plus the worker link): %v", counts)
	}
	if got := loggablePath(made.Path); strings.Contains(got, strings.TrimPrefix(made.Path, deployLogShareHookPrefix)) {
		t.Fatalf("token logged: %s", got)
	}
}
