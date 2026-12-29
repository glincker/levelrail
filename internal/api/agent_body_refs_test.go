package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentBodyRefsPerRoute(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dev-app", "prod-app", "own-app"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"devdb", "proddb"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDatabaseEnvironment(ctx, "proddb", "env_production"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prod-app", "own-app"} {
		if err := db.SetServiceEnvironment(ctx, name, "env_production"); err != nil {
			t.Fatal(err)
		}
	}
	agent := &store.APIToken{ID: "tok_1", AgentID: "agt_1", AgentName: "bot"}
	person := &store.APIToken{ID: "tok_2"}

	for _, route := range []string{
		"POST /api/v1/jobs/one-shot",
		"POST /api/v1/incidents/{id}/postmortem/action-issues",
		"POST /api/v1/git-connections/{id}/use-as-source",
		"POST /api/v1/apps/{name}/git-source",
		"POST /api/v1/storage/buckets",
		"POST /api/v1/private-networks",
		"POST /api/v1/apps/{name}/pipelines",
		"PUT /api/v1/log-archive",
		"PUT /api/v1/database-links/login",
		"POST /api/v1/apps/{name}/sqlite-move",
		"POST /api/v1/silences",
		"POST /api/v1/oncall/schedules",
		"POST /api/v1/app-addresses/check",
		"POST /api/v1/backup-drills",
		"POST /api/v1/static-sites",
		"POST /api/v1/projects/{id}/archive-export",
		"POST /api/v1/projects/{id}/clone",
		"POST /api/v1/projects/{id}/restore-points/{pointId}/restore",
		"POST /api/v1/environments/{id}/clone",
		"POST /api/v1/apps/import-bundle",
	} {
		t.Run(route, func(t *testing.T) {
			for name, tc := range map[string]struct {
				caller  *store.APIToken
				ref     resourceRef
				allowed bool
			}{
				"agent dev app":        {agent, appRef("dev-app"), true},
				"agent production app": {agent, appRef("prod-app"), false},
				"agent dev database":   {agent, databaseRef("devdb"), true},
				"agent production db":  {agent, databaseRef("proddb"), false},
				"agent unknown name":   {agent, appRef("missing"), true},
				"person":               {person, appRef("prod-app"), true},
			} {
				r := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil)
				r.Pattern = route
				r = r.WithContext(context.WithValue(r.Context(), tokenIdentityKey{}, tc.caller))
				rec := httptest.NewRecorder()
				if got := rt.authorizeAgentRefs(rec, r, tc.ref); got != tc.allowed {
					t.Errorf("%s: allowed = %v (%d %s), want %v", name, got, rec.Code, rec.Body.String(), tc.allowed)
				}
			}
		})
	}

	own := httptest.NewRequest(http.MethodPost, "/api/v1/apps/own-app/pipelines", nil)
	own.Pattern = "POST /api/v1/apps/{name}/pipelines"
	own.SetPathValue("name", "own-app")
	own = own.WithContext(context.WithValue(own.Context(), tokenIdentityKey{}, agent))
	if !rt.authorizeAgentRefs(httptest.NewRecorder(), own, appRef("own-app")) {
		t.Error("the path's own app was checked again")
	}
}
