package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func putBindSource(t *testing.T, rt *Router, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestGitSourceBindMountApprovalLifecycle(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	seedApp(t, db, "web")
	ctx := context.Background()

	const plaintext = "deploy-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_deploy", Name: "deployer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityDeploy, AbilityWriteSensitive}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	nonRoot := func(body string) *http.Request {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/git-source", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plaintext)
		return req
	}
	if rec := putBindSource(t, rt, nonRoot(gitSourceBindMountBody("/srv/data"))); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}

	cookie := loginTestSession(t, rt, db)
	if rec := putBindSource(t, rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/git-source", gitSourceBindMountBody("relative/dir"))); rec.Code != http.StatusBadRequest {
		t.Fatalf("root bad path status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if rec := putBindSource(t, rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/git-source", gitSourceBindMountBody("/srv/data"))); rec.Code != http.StatusCreated {
		t.Fatalf("root save status = %d; body = %s", rec.Code, rec.Body.String())
	}
	gs, err := db.GetGitSource(ctx, "web")
	if err != nil || !gs.BindMountsApproved {
		t.Fatalf("after root save: approved = %v, err = %v, want true", gs != nil && gs.BindMountsApproved, err)
	}

	// A non-root edit of the services map drops the approval.
	plain := `{"repo_url":"https://example.com/org/app.git","services":{"web":{"build":{"type":"dockerfile","path":"./Dockerfile"},"port":3001}}}`
	if rec := putBindSource(t, rt, nonRoot(plain)); rec.Code != http.StatusOK {
		t.Fatalf("non-root edit status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if gs, err = db.GetGitSource(ctx, "web"); err != nil || gs.BindMountsApproved {
		t.Fatalf("after non-root edit: approved = %v, err = %v, want false", gs != nil && gs.BindMountsApproved, err)
	}

	// A non-root repo change cannot keep an approval a root save granted.
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/app.git", Branch: "main", BuildType: "dockerfile", Services: map[string]spec.Service{"web": {Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}}}}, BindMountsApproved: true}); err != nil {
		t.Fatalf("seed approved: %v", err)
	}
	moved := `{"repo_url":"https://example.net/other/app.git","services":{"web":{"build":{"type":"dockerfile","path":"./Dockerfile"},"port":3000,"volumes":[{"hostPath":"/srv/data","path":"/data"}]}}}`
	if rec := putBindSource(t, rt, nonRoot(moved)); rec.Code != http.StatusForbidden {
		t.Fatalf("non-root repo change with bind mount status = %d, want 403", rec.Code)
	}
}

func TestSandboxCopyClearsBindMountApproval(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	seedApp(t, db, "web")
	ctx := context.Background()
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/app.git", Branch: "main", BuildType: "dockerfile", BindMountsApproved: true}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	src, err := rt.apps.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("load app: %v", err)
	}
	seedApp(t, db, "web-sbx")
	if _, err := rt.applySandboxOverrides(ctx, *src, "web-sbx", sandboxCreateRequest{Ref: "feature"}); err != nil {
		t.Fatalf("applySandboxOverrides: %v", err)
	}
	gs, err := db.GetGitSource(ctx, "web-sbx")
	if err != nil || gs.BindMountsApproved {
		t.Fatalf("sandbox copy approved = %v, err = %v, want false", gs != nil && gs.BindMountsApproved, err)
	}
}

func TestPushFanoutPassesBindMountApproval(t *testing.T) {
	for _, approved := range []bool{true, false} {
		rt, fb, db := siblingFanoutFixture(t, "", false)
		if err := db.SaveGitSource(context.Background(), store.GitSource{
			ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile", BindMountsApproved: approved,
			Services: map[string]spec.Service{"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}}}},
		}); err != nil {
			t.Fatalf("seed: %v", err)
		}
		pushSiblingFanout(rt)
		if fb.multiCalls != 1 || fb.lastMultiReq.AllowBindMounts != approved {
			t.Fatalf("approved=%v: multiCalls = %d, AllowBindMounts = %v", approved, fb.multiCalls, fb.lastMultiReq.AllowBindMounts)
		}
	}
}

func TestNarrowGitSourceSettersClearBindMountApproval(t *testing.T) {
	_, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	ctx := context.Background()
	seed := func() {
		if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://example.com/org/app.git", Branch: "main", BuildType: "dockerfile", BindMountsApproved: true}); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	for name, set := range map[string]func() error{
		"patterns": func() error { return db.SetGitSourceTriggerPatterns(ctx, "web", "v*", "release/*") },
		"mode":     func() error { return db.SetGitSourceTriggerMode(ctx, "web", spec.TriggerModeRelease) },
		"paths":    func() error { return db.SetGitSourceDeploySettings(ctx, "web", []string{"app/**"}, nil, true) },
	} {
		seed()
		if err := set(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if gs, err := db.GetGitSource(ctx, "web"); err != nil || gs.BindMountsApproved {
			t.Fatalf("%s: approved = %v, err = %v, want cleared", name, gs != nil && gs.BindMountsApproved, err)
		}
	}
}
