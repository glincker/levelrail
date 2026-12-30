package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertDatabaseScope(t *testing.T) {
	t.Parallel()
	rt, db, _ := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, n := range []string{"main", "other"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatalf("seed database: %v", err)
		}
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "main", Field: "url"}}}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	seedApp(t, db, "plain")

	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	body := func(rid string) string {
		return `{"name":"size","kind":"threshold","metric":"db_size_bytes.main","comparator":">","threshold":1,"resource_id":"` + rid + `","enabled":true}`
	}

	for _, rid := range []string{"database:other", "database:gone", "database:"} {
		if rec := do(http.MethodPost, "/api/v1/apps/web/alerts", body(rid)); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", rid, rec.Code)
		}
	}
	rec := do(http.MethodPost, "/api/v1/apps/web/alerts", body("database:main"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created ruleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ResourceID != "database:main" {
		t.Fatalf("ResourceID = %q", created.ResourceID)
	}
	var listed []ruleResource
	if err := json.Unmarshal(do(http.MethodGet, "/api/v1/apps/web/alerts", "").Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ResourceID != "database:main" {
		t.Errorf("listed = %+v", listed)
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/plain/alerts/"+created.ID, ""); rec.Code != http.StatusNotFound {
		t.Errorf("unlinked app delete = %d, want 404", rec.Code)
	}
	if rec := do(http.MethodDelete, "/api/v1/apps/web/alerts/"+created.ID, ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete = %d, want 204", rec.Code)
	}
}

func TestAlertDatabaseRuleOwnerApp(t *testing.T) {
	t.Parallel()
	db, adb := openTestDB(t), newTestAlertingDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db,
		WithAlertRules(adb), WithAlertNoise(adb), WithNotificationChannels(adb), WithNotificationChannelTester(&fakeRuleTester{}))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "shared", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	linked := func(name string) store.DesiredService {
		return store.DesiredService{Name: name, Image: "img:v1", Port: 3000,
			DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "shared", Field: "url"}}}
	}
	for _, n := range []string{"a", "b"} {
		if err := db.SaveDesiredService(ctx, linked(n)); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	seedApp(t, db, "plain")
	body := `{"name":"size","kind":"threshold","metric":"db_size_bytes.shared","comparator":">","threshold":1,"resource_id":"database:shared","enabled":true}`
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/a/alerts", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created ruleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	list := func(app string) []ruleResource {
		var out []ruleResource
		if err := json.Unmarshal(apiDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/"+app+"/alerts", "").Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Another app linking the same database has no say over the rule.
	if got := list("b"); len(got) != 0 {
		t.Errorf("app b lists %+v", got)
	}
	base := "/api/v1/apps/b/alerts/" + created.ID
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, base, body},
		{http.MethodDelete, base, ""},
		{http.MethodPost, base + "/test", ""},
		{http.MethodPost, base + "/silence", `{"duration":"1h"}`},
		{http.MethodGet, base + "/backtest", ""},
	} {
		if rec := apiDo(t, rt, cookie, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("app b %s %s = %d, want 404", c.method, c.path, rec.Code)
		}
	}

	owner := "/api/v1/apps/a/alerts/" + created.ID
	if rec := apiDo(t, rt, cookie, http.MethodPost, owner+"/test", ""); rec.Code != http.StatusOK {
		t.Errorf("test fire = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, owner+"/silence", `{"duration":"1h"}`); rec.Code != http.StatusCreated {
		t.Errorf("silence = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodGet, owner+"/backtest", ""); rec.Code != http.StatusOK {
		t.Errorf("backtest = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/a/alerts/copy", `{"targets":["b","plain"]}`)
	var copied copyAlertRulesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &copied); err != nil {
		t.Fatalf("copy: %d %s", rec.Code, rec.Body.String())
	}
	for _, res := range copied.Results {
		if res.App == "b" && len(res.Added) != 1 || res.App == "plain" && (len(res.Added) != 0 || len(res.Skipped) != 1) {
			t.Errorf("copy result = %+v", res)
		}
	}
	if got := list("b"); len(got) != 1 || got[0].ResourceID != "database:shared" {
		t.Errorf("app b after copy = %+v", got)
	}

	// Unlinking leaves the owner able to see and remove its rule, and the removal plan names it.
	unlinked := store.DesiredService{Name: "a", Image: "img:v1", Port: 3000}
	if err := db.SaveDesiredService(ctx, unlinked); err != nil {
		t.Fatal(err)
	}
	if got := list("a"); len(got) != 1 || got[0].ID != created.ID {
		t.Fatalf("owner after unlink = %+v", got)
	}
	items, err := rt.removalAlertItems(ctx, unlinked)
	if err != nil || len(items) != 1 || items[0].ID != created.ID || !items[0].Removable {
		t.Errorf("removal items = %+v, err = %v", items, err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodDelete, owner, ""); rec.Code != http.StatusNoContent {
		t.Errorf("owner delete = %d, want 204", rec.Code)
	}
}

func TestAlertRuleAppAction(t *testing.T) {
	t.Parallel()
	rt, db, _ := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts",
		`{"name":"cpu","kind":"threshold","metric":"cpu_percent","comparator":">","threshold":80,"action":"restart_app","enabled":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("attach restart = %d, body = %s", rec.Code, rec.Body.String())
	}
	for resource, want := range map[string]string{"service:gone": "skipped: app not found", "database:main": "skipped: not an app rule"} {
		got, err := rt.RunRuleAction(context.Background(), alerting.ActionRestartApp, resource, "r1")
		if err != nil || got != want {
			t.Errorf("%s: outcome = %q, err = %v, want %q", resource, got, err, want)
		}
	}
}
