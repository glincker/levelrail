package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func reliabilityApps(t *testing.T, rec *httptest.ResponseRecorder) map[string]reliabilityApp {
	t.Helper()
	var out reliabilityReport
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("report = %d %s (%v)", rec.Code, rec.Body, err)
	}
	apps := map[string]reliabilityApp{}
	for _, a := range out.Apps {
		apps[a.Name] = a
	}
	return apps
}

func TestReliabilityReportCountsAndVisibility(t *testing.T) {
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithAlertRules(adb), WithAlertNoise(adb))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedApp(t, db, "web")
	seedApp(t, db, "secret")
	now := time.Now().UTC()
	for _, a := range []store.DeployAttempt{
		{ID: "d1", ServiceName: "web", Status: store.DeployAttemptStatusSucceeded, StartedAt: now},
		{ID: "d2", ServiceName: "web", Status: store.DeployAttemptStatusFailed, StartedAt: now},
		{ID: "d3", ServiceName: "web", Status: store.DeployAttemptStatusFailed, StartedAt: now.AddDate(0, 0, -40)},
	} {
		a.Image, a.Source = "img:v1", store.DeployAttemptSourceImage
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: "web", Container: "c", At: now, OOMKilled: true}, 50); err != nil {
		t.Fatal(err)
	}
	// Two channels for one firing count once.
	for _, id := range []string{"h1", "h2"} {
		if err := adb.RecordHistory(ctx, alerting.HistoryEntry{ID: id, At: now, RuleID: "r1", App: "web", Event: alerting.EventFired}); err != nil {
			t.Fatal(err)
		}
	}

	get := func() map[string]reliabilityApp {
		return reliabilityApps(t, apiDo(t, rt, cookie, http.MethodGet, "/api/v1/reliability-report", ""))
	}
	web := get()["web"]
	if web.Deploys != 2 || web.DeploysFailed != 1 || web.DeploySuccess == nil || *web.DeploySuccess != 50 {
		t.Errorf("deploys = %+v", web)
	}
	if web.Restarts != 1 || web.OOMRestarts != 1 || web.Alerts != 1 || web.Uptime != nil {
		t.Errorf("counts = %+v", web)
	}
	if len(web.Daily) != reliabilityDefaultDays || web.Daily[len(web.Daily)-1].Restarts != 1 {
		t.Errorf("daily = %+v", web.Daily)
	}

	if rec := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/reliability-report?days=0", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("days=0 = %d", rec.Code)
	}

	denyTokenFor(t, db, AbilityRead, "app:secret")
	call := httptest.NewRecorder()
	rt.Handler().ServeHTTP(call, bearerRequest(http.MethodGet, "/api/v1/reliability-report", "", "tok-ws"))
	limited := reliabilityApps(t, call)
	if _, ok := limited["secret"]; ok || limited["web"].Name == "" {
		t.Errorf("limited caller apps = %v", limited)
	}
}
