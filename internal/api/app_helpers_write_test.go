package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestApplyHelpersConfigKeepsStoredEnv(t *testing.T) {
	svc := &store.DesiredService{Name: "web", Sidecars: []spec.Sidecar{{Name: "proxy", Image: "nginx:1", Env: map[string]string{"TOKEN": "s", "OLD": "x"}}}}
	cfg := appHelpersConfig{Sidecars: []appHelperSpec{{Name: "proxy", Image: "nginx:2", KeepEnv: []string{"TOKEN"}, Env: map[string]string{"A": "1"}}}}
	if err := applyHelpersConfig(svc, cfg); err != nil {
		t.Fatal(err)
	}
	if got := svc.Sidecars[0].Env; len(got) != 2 || got["TOKEN"] != "s" || got["A"] != "1" {
		t.Fatalf("env = %v", got)
	}
	if keys := helpersConfigOf(svc).Sidecars[0]; keys.Env != nil || len(keys.EnvKeys) != 2 {
		t.Fatalf("read leaks env values: %+v", keys)
	}
}

func TestApplyHelpersConfigRejects(t *testing.T) {
	for name, cfg := range map[string]appHelpersConfig{
		"init without command":  {Init: []appHelperSpec{{Name: "migrate"}}},
		"sidecar without image": {Sidecars: []appHelperSpec{{Name: "a"}}},
		"unknown kept env":      {Sidecars: []appHelperSpec{{Name: "a", Image: "nginx", KeepEnv: []string{"NOPE"}}}},
	} {
		if err := applyHelpersConfig(&store.DesiredService{Name: "web"}, cfg); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// A helper image runs with the app's env and volumes, so it passes the same gates as the app image.
func TestSetAppHelpersGatesImages(t *testing.T) {
	const path = "/api/v1/apps/web/helpers"
	digest := "@sha256:" + strings.Repeat("c", 64)
	policyRule := func(t *testing.T, rt *Router, c *http.Cookie) {
		t.Helper()
		body := `{"rules":{"allowed_registries":{"mode":"enforce","values":["ghcr.io"]}}}`
		if rec := serve(rt, authedRequest(t, c, http.MethodPut, "/api/v1/deploy-policies/org/org", body)); rec.Code != http.StatusOK {
			t.Fatalf("policy = %d %s", rec.Code, rec.Body)
		}
	}
	signed := func(t *testing.T, rt *Router, _ *http.Cookie) {
		t.Helper()
		_, pem := sigTestKey(t)
		rt.imageSigGate = &imagesig.Gate{Registry: downRegistry, Policy: func(context.Context, string) (string, []string, error) {
			return imagesig.ModeEnforce, []string{pem}, nil
		}}
	}
	missing := func(_ *testing.T, rt *Router, _ *http.Cookie) {
		WithImageCheck(fakeManifests{imageupdate.ErrImageNotFound})(rt)
	}
	for name, tc := range map[string]struct {
		setup func(*testing.T, *Router, *http.Cookie)
		body  string
		want  int
	}{
		"sidecar registry":     {policyRule, `{"sidecars":[{"name":"p","image":"evil.example.com/x:1"}]}`, http.StatusUnprocessableEntity},
		"init registry":        {policyRule, `{"init":[{"name":"m","image":"evil.example.com/x:1","command":["a"]}]}`, http.StatusUnprocessableEntity},
		"allowed registry":     {policyRule, `{"sidecars":[{"name":"p","image":"ghcr.io/a/x:1"}]}`, http.StatusOK},
		"stored image is kept": {policyRule, `{"sidecars":[{"name":"old","image":"docker.io/a/old:1","env":{"A":"1"}}]}`, http.StatusOK},
		"unsigned":             {signed, `{"sidecars":[{"name":"p","image":"ghcr.io/a/x` + digest + `"}]}`, http.StatusConflict},
		"missing in registry":  {missing, `{"sidecars":[{"name":"p","image":"ghcr.io/a/x:nope"}]}`, http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			stored := []spec.Sidecar{{Name: "old", Image: "docker.io/a/old:1"}}
			if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "ghcr.io/a/web:1", Port: 3000, Sidecars: stored}); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, rt, cookie)
			rec := serve(rt, authedRequest(t, cookie, http.MethodPut, path, tc.body))
			if rec.Code != tc.want {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
			svc, err := db.GetDesiredService(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			if refused := tc.want != http.StatusOK; refused && (len(svc.InitContainers) != 0 || len(svc.Sidecars) != 1 || svc.Sidecars[0].Name != "old") {
				t.Fatalf("a refused write was saved: %+v", svc)
			}
		})
	}
}

// Helpers from a repo's app.yaml never pass the PUT route, so the deploy pipeline runs the same gates.
func TestSpecDeployGatesHelperImages(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("c", 64)
	allowOnly := func(scope string) func(*testing.T, *Router, *store.DB, string) {
		return func(t *testing.T, _ *Router, db *store.DB, projectID string) {
			t.Helper()
			id := projectID
			if scope == policy.ScopeOrg {
				id = policy.OrgScopeID
			}
			// The readiness rule is about the app, so it must not refuse a helper.
			set := policy.Set{policy.RuleAllowedRegistries: {Mode: policy.ModeEnforce, Values: []string{"ghcr.io"}}, policy.RuleRequireReadiness: {Mode: policy.ModeEnforce}}
			if err := db.SetDeployPolicy(t.Context(), scope, id, set, "test"); err != nil {
				t.Fatal(err)
			}
		}
	}
	signed := func(t *testing.T, rt *Router, _ *store.DB, projectID string) {
		t.Helper()
		_, pem := sigTestKey(t)
		rt.imageSigGate = &imagesig.Gate{Registry: downRegistry, Policy: func(ctx context.Context, _ string) (string, []string, error) {
			if imagesig.ProjectIDFrom(ctx) != projectID {
				return "", nil, nil
			}
			return imagesig.ModeEnforce, []string{pem}, nil
		}}
	}
	missing := func(_ *testing.T, rt *Router, _ *store.DB, _ string) {
		WithImageCheck(fakeManifests{imageupdate.ErrImageNotFound})(rt)
	}
	for name, tc := range map[string]struct {
		setup  func(*testing.T, *Router, *store.DB, string)
		image  string
		stored bool
		refuse string
	}{
		"org policy":              {setup: allowOnly(policy.ScopeOrg), image: "evil.example.com/x:1", refuse: "blocked by deploy policy"},
		"project policy, new app": {setup: allowOnly(policy.ScopeProject), image: "evil.example.com/x:1", refuse: "blocked by deploy policy"},
		"already stored":          {setup: allowOnly(policy.ScopeOrg), image: "evil.example.com/x:1", stored: true, refuse: "blocked by deploy policy"},
		"allowed":                 {setup: allowOnly(policy.ScopeOrg), image: "ghcr.io/a/x:1"},
		"unsigned":                {setup: signed, image: "ghcr.io/a/x" + digest, refuse: "signature"},
		"missing in registry":     {setup: missing, image: "ghcr.io/a/x:nope", refuse: "not found"},
	} {
		for kind, svc := range map[string]spec.Service{
			"init":    {Init: []spec.InitContainer{{Name: "h", Image: tc.image, Command: []string{"a"}}}},
			"sidecar": {Sidecars: []spec.Sidecar{{Name: "h", Image: tc.image}}},
		} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				rt, db := newTestRouter(t)
				project := store.Project{ID: "p1", Name: "p1"}
				if err := db.SaveProject(t.Context(), project); err != nil {
					t.Fatal(err)
				}
				if tc.stored {
					row := store.DesiredService{Name: "web", Image: "ghcr.io/a/web:1", Port: 3000, InitContainers: svc.Init, Sidecars: svc.Sidecars}
					if err := db.SaveDesiredService(t.Context(), row); err != nil {
						t.Fatal(err)
					}
				}
				tc.setup(t, rt, db, project.ID)
				p := deploy.New(nil, db)
				p.SetHelperImageAdmitter(rt)
				svc.Port, svc.Build = 3000, spec.Build{Type: spec.BuildImage, Image: "ghcr.io/a/web:2"}
				_, err := p.Deploy(t.Context(), deploy.Request{ServiceName: "web", Service: svc, ProjectID: project.ID}, nil)
				if tc.refuse == "" {
					if err != nil {
						t.Fatalf("Deploy() error = %v", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), tc.refuse) {
					t.Fatalf("Deploy() error = %v, want %q", err, tc.refuse)
				}
				if row, err := db.GetDesiredService(t.Context(), "web"); err == nil && row.Image != "ghcr.io/a/web:1" {
					t.Fatalf("a refused deploy was saved: %+v", row)
				}
			})
		}
	}
}

// A tag can move after its signature was checked, so the checked digest is what gets saved.
func TestHelperImagesPinnedUnderSignatureRule(t *testing.T) {
	digest := "sha256:" + strings.Repeat("d", 64)
	want := "ghcr.io/a/x:1@" + digest
	const signer = "keyless:https://issuer.example|id@example.com"
	setup := func(t *testing.T, resolver stubResolver) (*Router, *store.DB, *http.Cookie) {
		t.Helper()
		rt, db, cookie := newSafetyRouter(t, resolver)
		if _, err := rt.RuntimeSettings().Set(t.Context(), runtimesettings.KeyPolicyImageSigners, json.RawMessage(`["`+signer+`"]`), "test"); err != nil {
			t.Fatal(err)
		}
		set := policy.Set{policy.RuleRequireSignature: {Mode: policy.ModeEnforce}}
		if err := db.SetDeployPolicy(t.Context(), policy.ScopeOrg, policy.OrgScopeID, set, "test"); err != nil {
			t.Fatal(err)
		}
		// Only the pinned reference has a verified verdict; the bare tag would be refused.
		rt.imageTrust.remember(signatureCacheKey(want, []string{signer}))
		return rt, db, cookie
	}
	const body = `{"init":[{"name":"m","image":"ghcr.io/a/x:1","command":["a"]}],"sidecars":[{"name":"p","image":"ghcr.io/a/x:1"}]}`

	t.Run("route", func(t *testing.T) {
		rt, db, cookie := setup(t, stubResolver{digest: digest})
		if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/helpers", body)); rec.Code != http.StatusOK {
			t.Fatalf("put = %d %s", rec.Code, rec.Body)
		}
		svc, err := db.GetDesiredService(t.Context(), "web")
		if err != nil || svc.InitContainers[0].Image != want || svc.Sidecars[0].Image != want {
			t.Fatalf("saved %+v %+v, %v; want %s", svc.InitContainers, svc.Sidecars, err, want)
		}
	})
	t.Run("route, tag not resolvable", func(t *testing.T) {
		rt, db, cookie := setup(t, stubResolver{err: errors.New("registry down")})
		if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/helpers", body)); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("put = %d %s", rec.Code, rec.Body)
		}
		if svc, err := db.GetDesiredService(t.Context(), "web"); err != nil || len(svc.Sidecars) != 0 {
			t.Fatalf("an unpinned helper was saved: %+v, %v", svc, err)
		}
	})
	for name, tc := range map[string]struct {
		resolver stubResolver
		refused  bool
	}{"pipeline": {stubResolver{digest: digest}, false}, "pipeline, tag not resolvable": {stubResolver{err: errors.New("registry down")}, true}} {
		t.Run(name, func(t *testing.T) {
			rt, db, _ := setup(t, tc.resolver)
			p := deploy.New(nil, db)
			p.SetHelperImageAdmitter(rt)
			svc := spec.Service{Port: 3000, Build: spec.Build{Type: spec.BuildImage, Image: "ghcr.io/a/web:2"}, Sidecars: []spec.Sidecar{{Name: "h", Image: "ghcr.io/a/x:1"}}}
			_, err := p.Deploy(t.Context(), deploy.Request{ServiceName: "web", Service: svc}, nil)
			if (err != nil) != tc.refused {
				t.Fatalf("Deploy() error = %v, refused want %v", err, tc.refused)
			}
			if row, gerr := db.GetDesiredService(t.Context(), "web"); gerr != nil || !tc.refused && row.Sidecars[0].Image != want || tc.refused && len(row.Sidecars) != 0 {
				t.Fatalf("row = %+v, %v", row, gerr)
			}
		})
	}
}
