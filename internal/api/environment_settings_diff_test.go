package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func settingsDiffFixture(t *testing.T, apps map[string]store.DesiredService) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.Environment{
		{ID: "env_stg", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-09-01T00:00:00Z"},
		{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-09-01T00:00:00Z"},
	} {
		if err := db.SaveEnvironment(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for name, svc := range apps {
		svc.Name, svc.Image = name, "shop:1"
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		env := "env_stg"
		if strings.HasSuffix(name, "production") {
			env = "env_prod"
		}
		if err := db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, cookie
}

func getSettingsDiff(t *testing.T, rt *Router, cookie *http.Cookie, a, b string) (environmentSettingsDiffResource, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/projects/proj_1/environments/settings-diff?a="+a+"&b="+b, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out environmentSettingsDiffResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, rec.Body.String()
}

var settingsDiffProbe = &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/up"}}

func TestEnvironmentSettingsDiff_PairsBothWaysAndHidesValues(t *testing.T) {
	rt, _, cookie := settingsDiffFixture(t, map[string]store.DesiredService{
		"web-staging":     {Port: 3000, Health: settingsDiffProbe, Env: map[string]string{"TOKEN_NAME": "plain-value"}},
		"web-production":  {Port: 4000},
		"jobs-staging":    {Port: 3000},
		"mail-production": {Port: 3000},
		"api-staging":     {Port: 3000},
		"staging-api":     {Port: 3000},
		"api-production":  {Port: 3000},
	})
	for _, dir := range [][2]string{{"env_stg", "env_prod"}, {"env_prod", "env_stg"}} {
		out, body := getSettingsDiff(t, rt, cookie, dir[0], dir[1])
		if strings.Contains(body, "plain-value") {
			t.Fatalf("a variable value leaked: %s", body)
		}
		status := map[string]string{}
		for _, row := range out.Apps {
			status[row.AppA+row.AppB] = row.Status
		}
		var pairs, unpaired int
		for names, s := range status {
			switch {
			case s == settingsDiffPaired && strings.Contains(names, "web-"):
				pairs++
			case s == settingsDiffCannotPair && strings.Contains(names, "api"):
				unpaired++
			}
		}
		if pairs != 1 || unpaired != 3 {
			t.Fatalf("%v: status = %v", dir, status)
		}
		if !strings.Contains(body, `"missing_in_a"`) || !strings.Contains(body, `"missing_in_b"`) {
			t.Fatalf("%v: missing apps not listed: %s", dir, body)
		}
	}
}

func TestEnvironmentSettingsDiff_HealthCopyRefusesProtectedAndChangedTarget(t *testing.T) {
	rt, db, cookie := settingsDiffFixture(t, map[string]store.DesiredService{
		"web-staging":    {Port: 3000},
		"web-production": {Port: 4000, Health: settingsDiffProbe},
	})
	out, _ := getSettingsDiff(t, rt, cookie, "env_prod", "env_stg")
	plan := out.Apps[0].HealthCopy
	if plan == nil || !plan.Allowed || !plan.PortDiffers || plan.TargetApp != "web-staging" {
		t.Fatalf("plan = %+v", plan)
	}
	put := func() int {
		rec := httptest.NewRecorder()
		req := authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web-staging/health", string(plan.After))
		req.Header.Set("If-Match", `"`+plan.TargetRevision+`"`)
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	if err := db.UpdateServiceHealth(context.Background(), "web-staging", &store.ServiceHealth{ReadyTimeout: 5}); err != nil {
		t.Fatal(err)
	}
	if code := put(); code != http.StatusConflict {
		t.Fatalf("changed target: status = %d", code)
	}
	if err := db.UpdateServiceHealth(context.Background(), "web-staging", nil); err != nil {
		t.Fatal(err)
	}
	if code := put(); code != http.StatusOK {
		t.Fatalf("copy: status = %d", code)
	}

	rt2, _, cookie2 := settingsDiffFixture(t, map[string]store.DesiredService{
		"web-staging":    {Port: 3000, Health: settingsDiffProbe},
		"web-production": {Port: 3000},
	})
	out2, _ := getSettingsDiff(t, rt2, cookie2, "env_stg", "env_prod")
	refused := out2.Apps[0].HealthCopy
	if refused == nil || refused.Allowed || refused.ReasonCode != healthCopyProtectedEnv {
		t.Fatalf("protected target = %+v", refused)
	}
}
