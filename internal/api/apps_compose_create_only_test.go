package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// A canvas paste must never replace an existing stack, and must be gated by its target project.
func TestComposeCreateOnlyAndProject(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seedScopeProject(t, db)
	putScopePolicy(t, rt, cookie, "project", "proj_s", `{"forbid_latest_tag":{"mode":"enforce"}}`)
	post := func(app, query, body string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/compose"+query, body)).Code
	}
	const pinned = "services:\n  web:\n    image: nginx:1\n"
	const latest = "services:\n  web:\n    image: nginx:latest\n"

	if code := post("stack", "?create_only=true", pinned); code != http.StatusOK {
		t.Fatalf("first create_only = %d, want 200", code)
	}
	if code := post("stack", "?create_only=true", latest); code != http.StatusConflict {
		t.Fatalf("second create_only = %d, want 409", code)
	}
	if code := post("stack", "", pinned); code != http.StatusOK {
		t.Fatalf("plain replace must keep working = %d", code)
	}

	if code := post("proj-stack", "?create_only=true&project_id=proj_s", latest); code != http.StatusUnprocessableEntity {
		t.Fatalf("project policy on paste = %d, want 422", code)
	}
	if code := post("proj-stack", "?create_only=true&project_id=proj_s", pinned); code != http.StatusOK {
		t.Fatalf("project paste = %d, want 200", code)
	}
	svc, err := rt.apps.GetDesiredService(context.Background(), "proj-stack-web")
	if err != nil || svc.ProjectID != "proj_s" {
		t.Fatalf("service project = %v, %v, want proj_s", svc, err)
	}
	// A replace with another project_id must not split the stack across projects.
	if code := post("proj-stack", "?project_id=proj_s", pinned+"  db:\n    image: redis:7\n"); code != http.StatusOK {
		t.Fatalf("replace with project = %d, want 200", code)
	}
	if db2, err := rt.apps.GetDesiredService(context.Background(), "proj-stack-db"); err != nil || db2.ProjectID != "" {
		t.Fatalf("added service project = %v, %v, want none", db2, err)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/stack/compose?create_only=true", pinned)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), msgNameUnavailable) {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body)
	}
	if code := post("ghost", "?project_id=nope", pinned); code != http.StatusNotFound {
		t.Fatalf("unknown project = %d, want 404", code)
	}
}
