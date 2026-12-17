package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestProjectPipelineSecretRefsNeedEnvWriteAbility(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	if err := db.SaveProject(context.Background(), store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	granted := newBranchTokenWith(t, db, "granted", []string{AbilityRead}, stmtDoc("Allow", `"write"`, `"project:p1"`))
	ci := newBranchTokenWith(t, db, "ci", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	writer := newBranchTokenWith(t, db, "writer", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	h := rt.Handler()
	call := func(token, method, path, run string) int {
		yaml := "version: 1\nname: s\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: " + run + "\n"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, bearerRequest(method, path, jsonBody(t, map[string]string{"yaml": yaml}), token))
		return rec.Code
	}
	const base = "/api/v1/projects/p1/scoped-pipelines"

	if got := call(granted, http.MethodPost, base, "echo hi"); got != http.StatusCreated {
		t.Fatalf("plain create = %d, want 201", got)
	}
	if got := call(granted, http.MethodPut, base+"/s", "echo ${{ secrets.TOKEN }}"); got != http.StatusForbidden {
		t.Errorf("secret update without write = %d, want 403", got)
	}
	if got := call(ci, http.MethodPut, base+"/s", "echo ${{ secrets.TOKEN }}"); got != http.StatusForbidden {
		t.Errorf("secret update from a CI token = %d, want 403", got)
	}
	if got := call(writer, http.MethodPut, base+"/s", "echo ${{ secrets.TOKEN }}"); got != http.StatusOK {
		t.Fatalf("secret update with write:sensitive = %d, want 200", got)
	}

	saved, err := db.GetPipelineByName(context.Background(), store.ProjectPipelineOwner("p1"), "s")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.AuthorizeSecretRefs(context.Background(), saved); err != nil {
		t.Fatalf("author still allowed, got %v", err)
	}
	if err := db.RevokeAPIToken(context.Background(), "writer"); err != nil {
		t.Fatal(err)
	}
	if err := rt.AuthorizeSecretRefs(context.Background(), saved); err == nil {
		t.Error("a revoked author must not vouch for secrets")
	}
}

func TestProjectPipelineSecretRefsRefuseRestrictedAgentTokens(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRoot})
	abilities := []string{AbilityRead, AbilityWrite, AbilityWriteSensitive}
	tok := store.APIToken{ID: "t_agent", Name: "agent", TokenHash: hashToken("agent-secret"), Abilities: abilities, OwnerUserID: owner.ID}
	if err := db.SaveAPIToken(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAgent(ctx, store.Agent{ID: "a1", OwnerUserID: owner.ID, Name: "bot", Status: store.AgentStatusActive,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkAgentToken(ctx, tok.ID, "a1"); err != nil {
		t.Fatal(err)
	}
	body := jsonBody(t, map[string]string{"yaml": "version: 1\nname: s\njobs:\n  t:\n    image: alpine\n    steps:\n      - run: echo ${{ secrets.TOKEN }}\n"})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/projects/p1/scoped-pipelines", body, "agent-secret"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("agent create = %d %s, want 403", rec.Code, rec.Body.String())
	}
	saved := store.Pipeline{AppName: store.ProjectPipelineOwner("p1"), GrantType: store.PrincipalTypeToken, GrantID: tok.ID}
	if err := rt.AuthorizeSecretRefs(ctx, saved); err == nil {
		t.Error("an agent token without production reach must not vouch for secrets")
	}
}
