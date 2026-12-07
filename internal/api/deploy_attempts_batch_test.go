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

func TestBatchDeployAttempts_MatchesPerAppRouteAndHidesOtherTeams(t *testing.T) {
	f := newTeamFixture(t)
	for _, app := range []string{appA, appB} {
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: app, Image: "nginx:2",
			Status: store.DeployAttemptStatusRefused, Error: "no space", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, path, ""))
		return rec
	}

	rec := get("/api/v1/apps-deploy-attempts?names=" + appA + "," + appB + ",missing," + appA)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Apps map[string]json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 || got.Apps[appA] == nil {
		t.Fatalf("want only %s, got %s", appA, rec.Body.String())
	}
	if hidden := get("/api/v1/apps/" + appB + "/deploy-attempts"); hidden.Code != http.StatusNotFound {
		t.Fatalf("per app route for the other team = %d", hidden.Code)
	}
	single := get("/api/v1/apps/" + appA + "/deploy-attempts")
	if want := strings.TrimSpace(single.Body.String()); string(got.Apps[appA]) != want {
		t.Fatalf("batch = %s\nper app = %s", got.Apps[appA], want)
	}

	many := make([]string, deployAttemptBatchMax+1)
	for i := range many {
		many[i] = "app" + strings.Repeat("x", i+1)
	}
	if rec := get("/api/v1/apps-deploy-attempts?names=" + strings.Join(many, ",")); rec.Code != http.StatusBadRequest {
		t.Fatalf("over the cap = %d", rec.Code)
	}
}

func TestRuntimeSettings_KeysNarrowsTheList(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	all := dashScopeGet[runtimeSettingsList](t, rt, cookie, "/api/v1/settings/runtime")
	if len(all.Settings) < 2 {
		t.Fatalf("catalog has %d settings", len(all.Settings))
	}
	a, b := all.Settings[0], all.Settings[1]
	got := dashScopeGet[runtimeSettingsList](t, rt, cookie, "/api/v1/settings/runtime?keys="+b.Key+","+a.Key+",no.such.key")
	if len(got.Settings) != 2 || got.Settings[0].Key != a.Key || got.Settings[1].Key != b.Key || got.Restart != all.Restart {
		t.Fatalf("narrowed = %+v restart %+v", got.Settings, got.Restart)
	}
	if none := dashScopeGet[runtimeSettingsList](t, rt, cookie, "/api/v1/settings/runtime?keys="); len(none.Settings) != 0 {
		t.Fatalf("empty keys returned %d settings", len(none.Settings))
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/settings/runtime?keys="+a.Key, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d", rec.Code)
	}
}
