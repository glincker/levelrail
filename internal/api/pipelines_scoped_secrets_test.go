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
