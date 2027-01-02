package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func coverageStates(t *testing.T, rec *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var out alertCoverageResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("coverage = %d %s (%v)", rec.Code, rec.Body, err)
	}
	states := map[string]string{}
	for _, row := range out.Rows {
		for _, c := range row.Cells {
			states[row.Name+"/"+c.Failure] = c.State
		}
	}
	return states
}

func TestAlertCoverageStatesAndVisibility(t *testing.T) {
	rt, db, adb := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedApp(t, db, "web")
	seedApp(t, db, "secret")
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []alerting.Rule{
		{ID: "r1", Name: "loop", Kind: alerting.KindCrashloop, ResourceID: "service:web", NotifyURL: "https://hooks.example.com/a", Enabled: true},
		{ID: "r2", Name: "down", Kind: alerting.KindAppUnhealthy, ResourceID: "service:web", Enabled: true},
		{ID: "default-database-down", Name: "db down", Kind: alerting.KindDatabaseDown, ResourceID: alerting.DefaultRuleResource, Severity: alerting.SeverityCritical, Enabled: true},
	} {
		if err := adb.SaveRule(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	got := coverageStates(t, apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-coverage", ""))
	for cell, want := range map[string]string{
		"web/crash_loop": coverCovered, "web/down": coverSilent, "web/deploy_failed": coverOff,
		"web/disk": coverNA, "web/backup_failed": coverNA, "secret/crash_loop": coverOff,
		"main/down": coverSilent, "main/backup_failed": coverNA, "main/crash_loop": coverOff,
	} {
		if got[cell] != want {
			t.Errorf("%s = %q, want %q", cell, got[cell], want)
		}
	}

	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/notification-channels", `{"name":"A","kind":"generic","notify_url":"https://hooks.example.com/b"}`)
	var ch struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ch); err != nil {
		t.Fatal(err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/alert-routes", `{"name":"db","kind":"database_down","channel_id":"`+ch.ID+`"}`); rec.Code != http.StatusCreated {
		t.Fatalf("route = %d %s", rec.Code, rec.Body)
	}
	got = coverageStates(t, apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-coverage", ""))
	if got["main/down"] != coverCovered || got["web/down"] != coverSilent {
		t.Errorf("after route: main/down = %q, web/down = %q", got["main/down"], got["web/down"])
	}

	denyTokenFor(t, db, AbilityRead, "app:secret")
	call := httptest.NewRecorder()
	rt.Handler().ServeHTTP(call, bearerRequest(http.MethodGet, "/api/v1/alert-coverage", "", "tok-ws"))
	limited := coverageStates(t, call)
	if _, ok := limited["secret/down"]; ok || limited["web/down"] == "" {
		t.Errorf("limited caller rows = %v", limited)
	}
}
