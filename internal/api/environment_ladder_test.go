package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestEnvironmentLadderAndPromoteNext(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_old", ProjectID: "proj_1", Name: "Staging", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	rec := call(http.MethodPost, "/api/v1/projects/proj_1/environments/ladder", `{}`)
	var got environmentLadderResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("ladder: %d %s", rec.Code, rec.Body.String())
	}
	if len(got.Created) != 2 || len(got.Existing) != 1 || got.Existing[0].ID != "env_old" {
		t.Fatalf("created %d existing %+v, want dev and production created, staging kept", len(got.Created), got.Existing)
	}
	if again := call(http.MethodPost, "/api/v1/projects/proj_1/environments/ladder", `{}`); !strings.Contains(again.Body.String(), `"created":[]`) {
		t.Fatalf("repeat call must create nothing: %s", again.Body.String())
	}
	prod := got.Created[1]
	if prod.Name != "production" || !prod.Protected {
		t.Fatalf("production = %+v, want protected", prod)
	}

	// An app in dev promotes into the ladder step after it; staging has no app yet.
	envs, err := db.ListEnvironmentsByProject(ctx, "proj_1")
	if err != nil || len(envs) != 3 || envs[0].Name != "dev" || envs[1].ID != "env_old" {
		t.Fatalf("order = %+v, err %v", envs, err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-dev", Image: "levelrail/web:2", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web-dev", "proj_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-dev", envs[0].ID); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodGet, "/api/v1/apps/web-dev/promote/preview?to=next", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "no app tagged") {
		t.Fatalf("no staging app: %d %s", rec.Code, rec.Body.String())
	}
	// A refused promote must not be replayed once the target app exists.
	promoteNext := func() *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web-dev/promote", `{"to":"next"}`)
		req.Header.Set("Idempotency-Key", "promote-web-dev")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := promoteNext(); rec.Code != http.StatusNotFound {
		t.Fatalf("first promote: %d %s", rec.Code, rec.Body.String())
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-stg", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web-stg", "proj_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-stg", "env_old"); err != nil {
		t.Fatal(err)
	}
	if rec := promoteNext(); rec.Header().Get("Idempotent-Replayed") != "" || rec.Code == http.StatusNotFound {
		t.Fatalf("retry replayed the earlier refusal: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "/api/v1/apps/web-dev/promote/preview?to=next", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"target_app":"web-stg"`) {
		t.Fatalf("next preview: %d %s", rec.Code, rec.Body.String())
	}
	// An app given only an environment takes that environment's project.
	if err := db.UpdateServiceProject(ctx, "web-dev", ""); err != nil {
		t.Fatal(err)
	}
	rec = call(http.MethodGet, "/api/v1/apps/web-dev/promote/preview?to=next", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"target_app":"web-stg"`) {
		t.Fatalf("no project on the source: %d %s", rec.Code, rec.Body.String())
	}
	// The last step has nowhere to go.
	if err := db.SetServiceEnvironment(ctx, "web-dev", prod.ID); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodGet, "/api/v1/apps/web-dev/promote/preview?to=next", ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "no environment after") {
		t.Fatalf("last step: %d %s", rec.Code, rec.Body.String())
	}
}

// A writer in another team gets the missing-project 404 and no ladder is made.
func TestEnvironmentLadder_HiddenProjectAnswersNotFound(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	before, err := f.db.ListEnvironmentsByProject(ctx, projB)
	if err != nil {
		t.Fatal(err)
	}
	dev := withCookie(f.cookies[store.TeamRoleDeveloper])
	if code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/projects/"+projB+"/environments/ladder", `{}`, dev); code != http.StatusNotFound || !strings.Contains(body, "project not found") {
		t.Fatalf("other team ladder = %d %s, want 404 project not found", code, body)
	}
	after, err := f.db.ListEnvironmentsByProject(ctx, projB)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("other team project environments = %d, want %d", len(after), len(before))
	}
	if code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/projects/"+projA+"/environments/ladder", `{}`, withCookie(f.cookies[store.TeamRoleOwner])); code != http.StatusOK {
		t.Fatalf("own team ladder = %d %s, want 200", code, body)
	}
}
