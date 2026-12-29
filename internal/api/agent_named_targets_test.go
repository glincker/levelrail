package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func namedTargetFixture(t *testing.T) (*Router, *store.DB, map[string]string) {
	t.Helper()
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db, tokens := gateFixture(t, store.AIControlModeOperate, []string{"dev"})
	ctx := context.Background()
	for name, env := range map[string]string{"devdb": "env_dev", "devdb2": "env_dev", "proddb": "env_production"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, tokens
}

func TestAgentLimits_BodyNamedTargets(t *testing.T) {
	for name, tc := range map[string]struct {
		target, body string
		refused      bool
	}{
		"connect limited database":   {"/api/v1/apps/devapp/connections", `{"database":"proddb"}`, true},
		"connect allowed database":   {"/api/v1/apps/devapp/connections", `{"database":"devdb"}`, false},
		"link into limited app":      {"/api/v1/databases/devdb/links", `{"app":"prodapp"}`, true},
		"link into allowed app":      {"/api/v1/databases/devdb/links", `{"app":"devapp"}`, false},
		"replace limited database":   {"/api/v1/databases/devdb/links", `{"app":"devapp","replaces":"proddb","env_var":"DATABASE_URL","field":"url"}`, true},
		"replace in limited app":     {"/api/v1/databases/devdb/links", `{"app":"prodapp","replaces":"devdb2","env_var":"DATABASE_URL","field":"url"}`, true},
		"replace allowed everything": {"/api/v1/databases/devdb/links", `{"app":"devapp","replaces":"devdb2","env_var":"DATABASE_URL","field":"url"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			rt, _, tokens := namedTargetFixture(t)
			rec := gateDo(rt, http.MethodPost, tc.target, tokens["agent-write"], tc.body)
			refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), msgAgentEnvLimit)
			if refused != tc.refused {
				t.Fatalf("%s = %d %s, want refused %v", tc.target, rec.Code, rec.Body.String(), tc.refused)
			}
		})
	}
}

func TestAgentLimits_AlertCopyTargets(t *testing.T) {
	experimental.Set(experimental.AIControl)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	rt, db, adb := newTestRouterWithAlerting(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, store.AIControlModeOperate, []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	for app, env := range map[string]string{"web": "env_dev", "api": "env_dev", "prod": "env_production"} {
		seedApp(t, db, app)
		if err := db.SetServiceEnvironment(ctx, app, env); err != nil {
			t.Fatal(err)
		}
	}
	if err := adb.SaveRule(ctx, alerting.Rule{ID: "cpu", Name: "High CPU", Kind: alerting.KindThreshold, ResourceID: "service:web", Metric: "cpu_percent", Comparator: alerting.GreaterThan, Threshold: 90, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	token, _, err := MintAgentAPIToken(ctx, db, "agent", []string{AbilityRead, AbilityWrite}, nil, agentIdentity{Name: "claude"}, "")
	if err != nil {
		t.Fatal(err)
	}
	rec := gateDo(rt, http.MethodPost, "/api/v1/apps/web/alerts/copy", token, `{"targets":["api","prod"]}`)
	var out copyAlertRulesResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("copy = %d %s", rec.Code, rec.Body.String())
	}
	got := map[string]string{}
	for _, res := range out.Results {
		got[res.App] = res.Status
	}
	if got["api"] != bulkStatusOK || got["prod"] != bulkStatusDenied {
		t.Fatalf("statuses = %v", got)
	}
	rules, err := adb.ListRulesForResource(ctx, "service:prod")
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules = %+v, err %v, want none", rules, err)
	}
}

func TestAgentLimits_ProjectDestination(t *testing.T) {
	for name, tc := range map[string]struct {
		target, project, scope string
		refused                bool
	}{
		"app into another project":              {"/api/v1/apps/devapp/project", "proj_2", "proj_1", true},
		"app within its project":                {"/api/v1/apps/devapp/project", "proj_1", "proj_1", false},
		"app out of an unwritable project":      {"/api/v1/apps/devapp/project", "proj_2", "proj_2", true},
		"database into another project":         {"/api/v1/databases/devdb/project", "proj_2", "proj_1", true},
		"database within its project":           {"/api/v1/databases/devdb/project", "proj_1", "proj_1", false},
		"database out of an unwritable project": {"/api/v1/databases/devdb/project", "proj_2", "proj_2", true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, tokens := namedTargetFixture(t)
			ctx := context.Background()
			for _, id := range []string{"proj_1", "proj_2"} {
				if err := db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_p1", ProjectID: "proj_1", Name: "dev", Kind: "dev", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SetServiceEnvironment(ctx, "devapp", "env_p1"); err != nil {
				t.Fatal(err)
			}
			if err := db.SetDatabaseEnvironment(ctx, "devdb", "env_p1"); err != nil {
				t.Fatal(err)
			}
			setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
			setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["`+tc.scope+`"]`)
			rec := gateDo(rt, http.MethodPut, tc.target, tokens["agent-write"], `{"project_id":"`+tc.project+`"}`)
			refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), msgAgentOutOfScope)
			if refused != tc.refused {
				t.Fatalf("move = %d %s, want refused %v", rec.Code, rec.Body.String(), tc.refused)
			}
		})
	}
}

func TestAgentLimits_ExternalDatabaseRefs(t *testing.T) {
	for name, tc := range map[string]struct {
		restricted, held bool
		scopedTo         string
		refusal          string
	}{
		"ordinary agent":                    {},
		"new reference without production":  {restricted: true, refusal: msgAgentNoProduction},
		"held reference without production": {restricted: true, held: true},
		"new reference outside projects":    {scopedTo: "proj_2", refusal: msgAgentOutOfScope},
		"new reference inside projects":     {scopedTo: "proj_1"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, tokens := namedTargetFixture(t)
			ctx := context.Background()
			for _, id := range []string{"proj_1", "proj_2"} {
				if err := db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
			}
			// The app always sits in proj_1; the database's project is what varies.
			dbProject := "proj_1"
			if tc.scopedTo == "proj_2" {
				dbProject = "proj_2"
			}
			if err := db.CreateExternalDatabase(ctx, store.ExternalDatabase{Name: "extdb", Engine: store.EnginePostgres, Host: "db.example.com", Port: 5432, ProjectID: dbProject}); err != nil {
				t.Fatal(err)
			}
			token := tokens["agent-write"]
			if tc.restricted {
				token = createTestAgent(t, rt, loginTestSession(t, rt, db)).Token
			}
			if tc.held {
				if err := db.SetServiceDatabaseEnvVar(ctx, "devapp", "DATABASE_URL", &store.DatabaseEnvRef{Database: "extdb", Field: "url"}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.scopedTo != "" {
				if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_p", ProjectID: "proj_1", Name: "dev", Kind: "dev", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
				if err := db.SetServiceEnvironment(ctx, "devapp", "env_p"); err != nil {
					t.Fatal(err)
				}
				setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
				setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_1"]`)
			}
			rec := gateDo(rt, http.MethodPost, "/api/v1/apps/devapp/connections", token, `{"database":"extdb","field":"url","env_var":"OTHER_URL"}`)
			if tc.refusal == "" {
				if rec.Code == http.StatusForbidden {
					t.Fatalf("connect = %d %s, want allowed", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), tc.refusal) {
				t.Fatalf("connect = %d %s, want %q", rec.Code, rec.Body.String(), tc.refusal)
			}
		})
	}
}
