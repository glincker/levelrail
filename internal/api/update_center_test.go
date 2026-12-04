package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbupgrade"
	"github.com/glincker/levelrail/internal/store"
)

func getUpdateCenter(t *testing.T, rt *Router, req *http.Request) (updateCenterResource, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out updateCenterResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, rec.Body.String()
}

func updateClassByName(t *testing.T, res updateCenterResource, name string) updateCenterClass {
	t.Helper()
	for _, c := range res.Classes {
		if c.Class == name {
			return c
		}
	}
	t.Fatalf("class %q missing", name)
	return updateCenterClass{}
}

func TestUpdateCenterScopedCaller(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	rt, db, ctx := f.rt, f.db, context.Background()
	cat, err := dbupgrade.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	rt.SetDatabaseUpgrader(&dbupgrade.Manager{Store: db, Advisor: dbupgrade.Advisor{Catalog: cat, EOLWarn: dbupgrade.DefaultEOLWarn}, Runner: &dbupgrade.Runner{Store: db, Catalog: cat}})
	for _, app := range []string{appA, appB} {
		if err := db.RecordImageAutoUpdateCheck(ctx, app, imageUpdateAvailable, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	u, err := rt.createLocalUserInTeam(ctx, "dev@instance.test", "", teamMatrixPassword, []string{AbilityRead}, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	res, body := getUpdateCenter(t, rt, authedRequest(t, sessionCookieForTest(t, rt, u.ID), http.MethodGet, "/api/v1/update-center", ""))
	for _, leak := range []string{appA, appB, dbA, dbB} {
		if strings.Contains(body, leak) {
			t.Errorf("default team member sees %q: %s", leak, body)
		}
	}
	for _, class := range []string{updateClassAgents, updateClassOS} {
		if c := updateClassByName(t, res, class); c.Status != updateStatusNoAccess {
			t.Errorf("%s status = %q, want no_access", class, c.Status)
		}
	}

	member, body := getUpdateCenter(t, rt, authedRequest(t, f.cookies[store.TeamRoleDeveloper], http.MethodGet, "/api/v1/update-center", ""))
	if c := updateClassByName(t, member, updateClassPlatform); c.Status != updateStatusNoAccess {
		t.Errorf("tenant platform = %q, want no_access", c.Status)
	}
	if c := updateClassByName(t, member, updateClassImages); c.Pending != 1 || !strings.Contains(body, appA) || strings.Contains(body, appB) {
		t.Errorf("team A member images = %+v", c)
	}
	if !strings.Contains(body, dbA) || strings.Contains(body, dbB) {
		t.Errorf("team A member databases not scoped: %s", body)
	}
}

func TestUpdateCenterAgentAndRoot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for name, env := range map[string]string{"devapp": "env_dev", "prodapp": "env_production"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecordImageAutoUpdateCheck(ctx, "prodapp", imageUpdateAvailable, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)

	root, _ := getUpdateCenter(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/update-center", ""))
	if c := updateClassByName(t, root, updateClassImages); c.Status != updateStatusPending || c.Unknown != 1 {
		t.Errorf("root images = %+v, want 1 pending and 1 never checked", c)
	}
	if c := updateClassByName(t, root, updateClassPlatform); c.Status != updateStatusUnknown {
		t.Errorf("platform with nothing cached = %q, want unknown", c.Status)
	}
	if c := updateClassByName(t, root, updateClassOS); c.Status != updateStatusUnknown {
		t.Errorf("os without a reading = %q, want unknown", c.Status)
	}

	token := createTestAgent(t, rt, cookie).Token
	agent, body := getUpdateCenter(t, rt, bearerRequest(http.MethodGet, "/api/v1/update-center", "", token))
	if strings.Contains(body, "prodapp") {
		t.Errorf("agent sees a production app: %s", body)
	}
	for _, class := range []string{updateClassAgents, updateClassOS} {
		if c := updateClassByName(t, agent, class); c.Status != updateStatusNoAccess {
			t.Errorf("agent %s status = %q, want no_access", class, c.Status)
		}
	}
}
