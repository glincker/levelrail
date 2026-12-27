package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

// A clone starts with empty volumes, so only spec rules may gate it: a spec rule
// refuses a bad image, while require_recent_backup never blocks a good one.
func TestClonePathsPolicyGate(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	seed := func(name, image, env string) {
		svc := store.DesiredService{Name: name, Image: image, Port: 80, ProjectID: "proj_1",
			Volumes: []store.ServiceVolume{{Name: "app-" + name + "-data", ContainerPath: "/data"}}}
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatal(err)
		}
		if env != "" {
			if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"env_bad", "env_ok"} {
		if err := db.SaveEnvironment(ctx, store.Environment{ID: id, ProjectID: "proj_1", Name: id, CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	seed("badapp", "nginx:latest", "env_bad")
	seed("okapp", "nginx:1", "env_ok")
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"forbid_latest_tag":{"mode":"enforce"},"require_recent_backup":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put policy = %d %s", put.Code, put.Body)
	}

	cases := []struct {
		name, path, body string
		want             int
	}{
		{"app clone bad image", "/api/v1/apps/badapp/clone", `{"new_name":"bad-copy"}`, http.StatusUnprocessableEntity},
		{"app clone bad image override", "/api/v1/apps/badapp/clone?override_policy=true&override_policy_reason=ok&override_policy_codes=bad-copy2:policy_latest_tag_forbidden", `{"new_name":"bad-copy2"}`, http.StatusCreated},
		{"app clone good image with volume", "/api/v1/apps/okapp/clone", `{"new_name":"ok-copy"}`, http.StatusCreated},
		{"env clone bad image", "/api/v1/environments/env_bad/clone", `{"new_environment_name":"bad-2"}`, http.StatusUnprocessableEntity},
		{"env clone good image with volume", "/api/v1/environments/env_ok/clone", `{"new_environment_name":"ok-2"}`, http.StatusCreated},
	}
	for _, c := range cases {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, c.path, c.body))
		if rec.Code != c.want {
			t.Fatalf("%s = %d, want %d: %s", c.name, rec.Code, c.want, rec.Body)
		}
		if c.want == http.StatusUnprocessableEntity {
			var b policyViolationBody
			_ = json.Unmarshal(rec.Body.Bytes(), &b)
			if b.Code != policy.CodeViolation || len(b.Violations) != 1 || b.Violations[0].Code != policy.CodeLatestTag {
				t.Fatalf("%s body = %s", c.name, rec.Body)
			}
		}
	}
	if _, err := db.GetDesiredService(ctx, "bad-copy"); err == nil {
		t.Fatal("refused clone left an app behind")
	}
}

func TestProjectCloneAndCanaryPolicyGate(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	if err := db.SaveProject(ctx, store.Project{ID: "proj_c", Name: "shop", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	vol := func(app string) []store.ServiceVolume {
		return []store.ServiceVolume{{Name: "app-" + app + "-data", ContainerPath: "/data"}}
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "api", Image: "nginx:latest", Port: 80, Volumes: vol("api")}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "api", "proj_c"); err != nil {
		t.Fatal(err)
	}
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"forbid_latest_tag":{"mode":"enforce"},"require_recent_backup":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put policy = %d %s", put.Code, put.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_c/clone", `{"name":"shop","include":{"domains":"none"}}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("project clone bad image = %d %s", rec.Code, rec.Body)
	}
	if list, _ := db.ListProjects(ctx); len(list) != 1 {
		t.Fatalf("refused project clone left %d projects", len(list))
	}

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1@" + oldDigest, Port: 80, Volumes: vol("web")}); err != nil {
		t.Fatal(err)
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:latest","weight":10}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("canary bad image = %d %s", rec.Code, rec.Body)
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":10}`); rec.Code != http.StatusCreated {
		t.Fatalf("canary good image with volume = %d %s", rec.Code, rec.Body)
	}
}

func TestPlatformImportPolicyGate(t *testing.T) {
	t.Setenv(platformimport.AllowLoopbackEnv, "true")
	src := newImportSourceServer(t)
	db := openTestDB(t)
	rt := NewRouter(nil, testBrand(), db, WithSecretSetter(&fakeSecretSetter{}))
	cookie := loginTestSession(t, rt, db)
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"require_image_digest":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put policy = %d %s", put.Code, put.Body)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/imports/platform/apply", importBody(src.URL)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("import of an unpinned image = %d %s", rec.Code, rec.Body)
	}
	if _, err := db.GetDesiredService(t.Context(), "storefront"); err == nil {
		t.Fatal("refused import created an app")
	}
}
