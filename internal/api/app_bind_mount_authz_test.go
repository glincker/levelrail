package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func bindMountApp(t *testing.T, db *store.DB, abilities []string) string {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "levelrail/web:1", Port: 3000,
		BindMounts: []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/host"}},
	}); err != nil {
		t.Fatalf("seed web: %v", err)
	}
	const token = "bind-mount-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bm", Name: "bm", TokenHash: hashToken(token), Abilities: abilities}); err != nil {
		t.Fatalf("save token: %v", err)
	}
	return token
}

func TestBindMountApp_RunChangeNeedsRoot(t *testing.T) {
	for name, tc := range map[string]struct{ method, path, body string }{
		"update image":   {http.MethodPut, "/api/v1/apps/web", `{"image":"levelrail/web:2","port":3000}`},
		"update command": {http.MethodPut, "/api/v1/apps/web", `{"command":["sh"]}`},
		"deploy image":   {http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"levelrail/web:2"}`},
		"update hooks":   {http.MethodPut, "/api/v1/apps/web", `{"hooks":{"pre_deploy":"cp -r /host /tmp"}}`},
		"update probe":   {http.MethodPut, "/api/v1/apps/web", `{"health":{"readiness":{"exec":["sh","-c","id"]}}}`},
		"update env":     {http.MethodPut, "/api/v1/apps/web", `{"env":{"NODE_OPTIONS":"--require /tmp/x.js"}}`},
		"update loader":  {http.MethodPut, "/api/v1/apps/web", `{"env":{"LD_PRELOAD":"/tmp/x.so"}}`},
		"update secret":  {http.MethodPut, "/api/v1/apps/web", `{"secret_env":["NODE_OPTIONS"]}`},
		"merge env":      {http.MethodPut, "/api/v1/apps/web/env", `{"set":{"NODE_OPTIONS":"--require /tmp/x.js"}}`},
		"set probe":      {http.MethodPut, "/api/v1/apps/web/health", `{"readiness":{"exec":["sh","-c","id"]}}`},
		"canary image":   {http.MethodPost, "/api/v1/apps/web/canary", `{"image":"levelrail/web:2"}`},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			token := bindMountApp(t, db, []string{AbilityRead, AbilityWrite, AbilityDeploy})

			rec := serve(rt, bearerRequest(tc.method, tc.path, tc.body, token))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || got.Image != "levelrail/web:1" || len(got.Command) != 0 || len(got.Env) != 0 || got.Hooks != nil || got.Health != nil {
				t.Errorf("app = %+v, err = %v, want it unchanged", got, err)
			}
		})
	}
}

func TestAppClone_BindMountsNeedRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		want      int
	}{
		"write": {[]string{AbilityRead, AbilityWrite}, 0},
		"root":  {[]string{AbilityRoot}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			token := bindMountApp(t, db, tc.abilities)

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/clone", `{"new_name":"copy"}`, token))
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(context.Background(), "copy")
			if err != nil {
				t.Fatalf("load clone: %v", err)
			}
			if len(got.BindMounts) != tc.want {
				t.Errorf("BindMounts = %v, want %d", got.BindMounts, tc.want)
			}
		})
	}
}

func TestEnvironmentClone_BindMountsNeedRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		want      int
	}{
		"deploy": {[]string{AbilityRead, AbilityDeploy}, 0},
		"root":   {[]string{AbilityRoot}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			seedCloneFixture(t, db)
			ctx := context.Background()
			web, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatalf("load web: %v", err)
			}
			web.BindMounts = []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/host"}}
			if err := db.SaveDesiredService(ctx, *web); err != nil {
				t.Fatalf("save web: %v", err)
			}
			const raw = "bind-mount-clone"
			if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bm", Name: "bm", TokenHash: hashToken(raw), Abilities: tc.abilities}); err != nil {
				t.Fatalf("save token: %v", err)
			}

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/environments/env_src/clone", `{"new_environment_name":"copy"}`, raw))
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(ctx, "web-copy")
			if err != nil {
				t.Fatalf("load clone: %v", err)
			}
			if len(got.BindMounts) != tc.want {
				t.Errorf("BindMounts = %v, want %d", got.BindMounts, tc.want)
			}
		})
	}
}

const bindMountRepo = "https://example.com/org/app.git"

// bindMountSourceRouter has "web" with a stored git and archive source, and a source app next to it to promote from.
func bindMountSourceRouter(t *testing.T, mounted bool, abilities []string) (*Router, *store.DB, *fakeBuilder, string) {
	t.Helper()
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	fb := &fakeBuilder{tag: "levelrail/web:built", notify: make(chan deploy.Request, 4)}
	rt.builder = fb
	rt.fetch = newFakeFetch(t.TempDir(), nil).fetch
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)
	ctx := context.Background()
	token := bindMountApp(t, db, abilities)
	web, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("load web: %v", err)
	}
	if !mounted {
		web.BindMounts = nil
		if err := db.SaveDesiredService(ctx, *web); err != nil {
			t.Fatalf("save web: %v", err)
		}
	}
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_live", ProjectID: "proj_1", Name: "live", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatalf("seed environment: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-staging", Image: "levelrail/web:9", Port: 3000}); err != nil {
		t.Fatalf("seed source app: %v", err)
	}
	for _, name := range []string{"web", "web-staging"} {
		if err := db.UpdateServiceProject(ctx, name, "proj_1"); err != nil {
			t.Fatalf("project %s: %v", name, err)
		}
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_live"); err != nil {
		t.Fatalf("tag web: %v", err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: bindMountRepo, Branch: "main", BuildType: spec.BuildDockerfile}); err != nil {
		t.Fatalf("seed git source: %v", err)
	}
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceSecretKey, "shh"); err != nil {
		t.Fatalf("seed webhook secret: %v", err)
	}
	if err := db.SaveAppArchiveSource(ctx, store.AppArchiveSource{AppName: "web", Kind: store.ArchiveSourceURL, URL: "https://example.invalid/a.tgz", SHA256: strings.Repeat("a", 64), BuildType: spec.BuildDockerfile}); err != nil {
		t.Fatalf("seed archive source: %v", err)
	}
	return rt, db, fb, token
}

func TestBindMountApp_EveryDeployPathNeedsRoot(t *testing.T) {
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	cases := map[string]struct{ method, path, body string }{
		"image build":          {http.MethodPost, "/apps/web/builds", `{"build":{"type":"image","image":"levelrail/web:2"}}`},
		"uploaded build":       {http.MethodPost, "/apps/web/builds", `{"upload_hash":"` + strings.Repeat("a", 64) + `"}`},
		"inline build":         {http.MethodPost, "/apps/web/builds", `{"inline_source":{"dockerfile":"FROM alpine"}}`},
		"other repo build":     {http.MethodPost, "/apps/web/builds", `{"repo_url":"https://example.com/other/app.git","ref":"main"}`},
		"other ref build":      {http.MethodPost, "/apps/web/builds", `{"repo_url":"` + bindMountRepo + `","ref":"feature"}`},
		"other file build":     {http.MethodPost, "/apps/web/builds", `{"repo_url":"` + bindMountRepo + `","ref":"main","build":{"path":"Other.Dockerfile"}}`},
		"scheduled image":      {http.MethodPost, "/apps/web/scheduled-deploys", `{"run_at":"` + at + `","image":"levelrail/web:2"}`},
		"scheduled ref":        {http.MethodPost, "/apps/web/scheduled-deploys", `{"run_at":"` + at + `","ref":"feature"}`},
		"repeat schedule":      {http.MethodPut, "/apps/web/schedule", `{"cron":"0 3 * * *","branch":"feature"}`},
		"build hook branch":    {http.MethodPost, "/apps/web/build-hooks", `{"name":"ci","branch":"feature"}`},
		"promote":              {http.MethodPost, "/apps/web-staging/promote", `{"to":"env_live","target":"web","confirm":true}`},
		"scheduled promote":    {http.MethodPost, "/apps/web-staging/promote", `{"to":"env_live","target":"web","confirm":true,"run_at":"` + at + `"}`},
		"git source":           {http.MethodPut, "/apps/web/git-source", `{"repo_url":"https://example.com/other/app.git"}`},
		"git source branch":    {http.MethodPost, "/apps/web/git-source/deploy", `{"branch":"feature"}`},
		"git source build":     {http.MethodPut, "/apps/web/git-source/build", `{"build_type":"dockerfile","build_path":"Other.Dockerfile"}`},
		"git source by fanout": {http.MethodPut, "/apps/web-staging/git-source", `{"repo_url":"https://example.com/other/app.git","additional_services":{"web":{"build_type":"dockerfile"}}}`},
		"archive source":       {http.MethodPut, "/apps/web/archive-source", `{"kind":"url","url":"https://example.invalid/b.tgz","sha256":"` + strings.Repeat("b", 64) + `","build_type":"dockerfile"}`},
		"archive deploy":       {http.MethodPost, "/apps/web/archive-source/deploy", ``},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			for _, who := range []struct {
				label     string
				mounted   bool
				abilities []string
				refused   bool
			}{
				{"deployer with mounts", true, []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}, true},
				{"deployer without mounts", false, []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}, false},
				{"root with mounts", true, []string{AbilityRoot}, false},
			} {
				rt, _, _, token := bindMountSourceRouter(t, who.mounted, who.abilities)
				rec := serve(rt, bearerRequest(tc.method, "/api/v1"+tc.path, tc.body, token))
				refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), msgBindMountRun)
				if refused != who.refused {
					t.Errorf("%s: status = %d, refused = %v, want %v; body = %s", who.label, rec.Code, refused, who.refused, rec.Body.String())
				}
				if !who.refused && (rec.Code == http.StatusForbidden || rec.Code == http.StatusNotFound || rec.Code == http.StatusInternalServerError) {
					t.Errorf("%s: status = %d, the request never reached the gated step; body = %s", who.label, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

func TestBindMountApp_StoredSourceStillDeploys(t *testing.T) {
	deployer := []string{AbilityRead, AbilityWrite, AbilityDeploy}
	for name, send := range map[string]func(rt *Router, token string) *httptest.ResponseRecorder{
		"push": func(rt *Router, _ string) *httptest.ResponseRecorder { return pushSiblingFanout(rt) },
		"rebuild": func(rt *Router, token string) *httptest.ResponseRecorder {
			return serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/builds", `{"repo_url":"`+bindMountRepo+`","ref":"main"}`, token))
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, _, fb, token := bindMountSourceRouter(t, true, deployer)
			if rec := send(rt, token); rec.Code >= http.StatusBadRequest {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			select {
			case req := <-fb.notify:
				if req.Stored == nil || len(req.Stored.BindMounts) != 1 {
					t.Errorf("Stored = %+v, want the host mount kept", req.Stored)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the approved source was not built")
			}
		})
	}
}

func TestBindMountApp_PlainSettingsStayOpen(t *testing.T) {
	rt, _, _, token := bindMountSourceRouter(t, true, []string{AbilityRead, AbilityWrite, AbilityDeploy})
	for _, body := range []string{`{"env":{"LOG_LEVEL":"debug"}}`, `{"health":{"readiness":{"path":"/healthz"}}}`} {
		if rec := serve(rt, bearerRequest(http.MethodPut, "/api/v1/apps/web", body, token)); rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, body = %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestBindMountApp_ScheduledEditNeedsRoot(t *testing.T) {
	rt, db, _, token := bindMountSourceRouter(t, true, []string{AbilityRead, AbilityDeploy})
	d, err := db.CreateScheduledDeploy(context.Background(), store.ScheduledDeploy{ServiceName: "web", Kind: store.ScheduledDeployKindImage,
		Image: "levelrail/web:1", RunAt: time.Now().Add(time.Hour), CreatedByType: store.PrincipalTypeToken, CreatedBy: "bm"})
	if err != nil {
		t.Fatalf("seed schedule: %v", err)
	}
	for _, body := range []string{`{"image":"levelrail/web:2"}`, `{"ref":"feature"}`} {
		if rec := serve(rt, bearerRequest(http.MethodPatch, "/api/v1/apps/web/scheduled-deploys/"+d.ID, body, token)); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403; body = %s", body, rec.Code, rec.Body.String())
		}
	}
}

// A stored row can predate the gate or the mounts, so the run checks its requester again.
func TestBindMountApp_ScheduledRunChecksRequester(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		want      string
	}{
		"deployer": {[]string{AbilityRead, AbilityDeploy}, "levelrail/web:1"},
		"root":     {[]string{AbilityRoot}, "levelrail/web:2"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _, _ := bindMountSourceRouter(t, true, tc.abilities)
			_, err := rt.ExecuteScheduledDeploy(context.Background(), store.ScheduledDeploy{ID: "sdep_1", ServiceName: "web", Kind: store.ScheduledDeployKindImage,
				Image: "levelrail/web:2", CreatedByType: store.PrincipalTypeToken, CreatedBy: "bm"})
			got, gerr := db.GetDesiredService(context.Background(), "web")
			if gerr != nil || got.Image != tc.want {
				t.Errorf("image = %+v (%v), run error = %v, want %s", got, gerr, err, tc.want)
			}
		})
	}
}
