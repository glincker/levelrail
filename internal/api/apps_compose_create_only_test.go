package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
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

type failingServiceLookup struct {
	AppStore
	name string
}

func (f failingServiceLookup) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	if name == f.name {
		return nil, errors.New("read failed")
	}
	return f.AppStore.GetDesiredService(ctx, name)
}

// A plain app holding the stack name, or a name the stack derives, must survive a create_only deploy.
func TestComposeCreateOnlyKeepsPlainApps(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	ctx := context.Background()
	for _, n := range []string{"solo", "pair-web"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "redis:7", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	post := func(app string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/compose?create_only=true", "services:\n  web:\n    image: nginx:1\n")).Code
	}
	for app, plain := range map[string]string{"solo": "solo", "pair": "pair-web"} {
		if code := post(app); code != http.StatusConflict {
			t.Errorf("%s = %d, want 409", app, code)
		}
		if svc, err := db.GetDesiredService(ctx, plain); err != nil || svc.Image != "redis:7" {
			t.Errorf("%s = %v, %v, want it unchanged", plain, svc, err)
		}
	}

	rt.apps = failingServiceLookup{AppStore: rt.apps, name: "blind-web"}
	if code := post("blind"); code != http.StatusInternalServerError {
		t.Errorf("unreadable name = %d, want 500", code)
	}
	if _, err := db.GetDesiredService(ctx, "blind-web"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("blind-web saved despite read failure: %v", err)
	}
}
