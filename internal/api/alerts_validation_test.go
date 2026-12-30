package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertRuleDatabaseSizeNeedsDatabaseScope(t *testing.T) {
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
		DatabaseEnv: map[string]store.DatabaseEnvRef{
			"DATABASE_URL": {Database: "main", Field: "url"},
			"OTHER_URL":    {Database: "other", Field: "url"},
		}}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	for _, rid := range []string{"", "app:web", "database:other"} {
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts",
			`{"name":"size","kind":"threshold","metric":"db_size_bytes.main","comparator":">","threshold":1,"resource_id":"`+rid+`","enabled":true}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "database:main") {
			t.Errorf("resource_id %q: status = %d, body = %s", rid, rec.Code, rec.Body.String())
		}
	}
}

func TestAlertRuleNameRejectsControlCharacters(t *testing.T) {
	t.Parallel()
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	seedApp(t, db, "copy")
	body := func(name string) string {
		raw, err := json.Marshal(ruleResource{Name: name, Kind: "threshold", Metric: "cpu_percent", Comparator: ">", Threshold: 1, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts", body("ok"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created ruleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a\nb", "a\x1b[31m", "a\x7f", "a\u009bm"} {
		if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts", body(name)); rec.Code != http.StatusBadRequest {
			t.Errorf("create %q = %d, want 400", name, rec.Code)
		}
		if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/alerts/"+created.ID, body(name)); rec.Code != http.StatusBadRequest {
			t.Errorf("update %q = %d, want 400", name, rec.Code)
		}
	}

	// A row stored before the check must not spread through a copy.
	if err := adb.SaveRule(context.Background(), alerting.Rule{ID: "old", Name: "old\u009b", Kind: alerting.KindThreshold,
		ResourceID: resourceIDForApp("web"), Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	rec = apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/alerts/copy", `{"targets":["copy"]}`)
	var res copyAlertRulesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("copy status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(res.Results) != 1 || len(res.Results[0].Added) != 1 || res.Results[0].Added[0] != "ok" ||
		len(res.Results[0].Skipped) != 1 || res.Results[0].Skipped[0].Reason != msgRuleNameControlChars {
		t.Errorf("copy = %+v", res.Results)
	}
}
