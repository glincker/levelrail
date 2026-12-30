package api

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const preloadValue = "--require /tmp/x.js"

// duringBuild runs a hook while the image builds, when no app lock is held.
type duringBuild struct {
	builtImages
	hook func()
}

func (b duringBuild) Build(ctx context.Context, req build.Request, p func(build.ProgressEvent)) (*build.Result, error) {
	b.hook()
	return b.builtImages.Build(ctx, req, p)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func mountsOf(t *testing.T, db *store.DB, name string) int {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), name)
	must(t, err)
	return len(svc.BindMounts)
}

// A stored approval covers the mounts and the env of the approved spec, not what the app gained since.
func TestSpecDeploy_GainedMountsBesideRunKeys(t *testing.T) {
	ctx := context.Background()
	own := map[string]spec.EnvVar{"NODE_OPTIONS": {Value: "--max-old-space-size=256"}}
	merge := func(key string) func(*testing.T, *store.DB) {
		return func(t *testing.T, db *store.DB) {
			_, err := db.MergeServiceEnv(ctx, "shop-web", map[string]string{key: preloadValue}, nil)
			must(t, err)
		}
	}
	for name, tc := range map[string]struct {
		before, during func(*testing.T, *store.DB)
		env            map[string]spec.EnvVar
		liveRoot       bool
		refused        bool
	}{
		"nothing set":            {},
		"plain key during build": {during: merge("LOG_LEVEL")},
		"run key during build":   {during: merge("NODE_OPTIONS"), refused: true},
		"spec key replaced":      {env: own, during: merge("NODE_OPTIONS")},
		"spec sets it":           {env: own},
		"project key": {refused: true, before: func(t *testing.T, db *store.DB) {
			must(t, db.UpdateServiceProject(ctx, "shop-web", "proj_s"))
			must(t, db.SetProjectEnvVars(ctx, "proj_s", map[string]string{"NODE_OPTIONS": preloadValue}))
		}},
		"environment key": {refused: true, before: func(t *testing.T, db *store.DB) {
			must(t, db.SetServiceEnvironment(ctx, "shop-web", "env_strict"))
			must(t, db.SetEnvironmentEnvVars(ctx, "env_strict", map[string]string{"NODE_OPTIONS": preloadValue}))
		}},
		"database link during build": {refused: true, during: func(t *testing.T, db *store.DB) {
			must(t, db.SetServiceDatabaseEnvVar(ctx, "shop-web", "NODE_OPTIONS", &store.DatabaseEnvRef{Database: "orders", Field: "url"}))
		}},
		"database attachment": {refused: true, before: func(t *testing.T, db *store.DB) {
			must(t, db.UpdateServiceDatabaseAttachment(ctx, "shop-web", &store.DatabaseAttachment{DatabaseName: "orders", EnvVar: "NODE_OPTIONS", Field: "url"}))
		}},
		"live root": {liveRoot: true, during: merge("NODE_OPTIONS")},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			seedScopeProject(t, db)
			must(t, db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "orders", Engine: "postgres", Version: "16"}))
			must(t, db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-web", Image: "shop-web:1", Port: 3000}))
			if tc.before != nil {
				tc.before(t, db)
			}
			dir := t.TempDir()
			must(t, os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
			p := deploy.New(duringBuild{hook: func() {
				if tc.during != nil {
					tc.during(t, db)
				}
			}}, db, deploy.WithAppStore(db))
			p.SetPortAdmitter(rt)
			p.SetMountAdmitter(rt)
			out, err := p.DeploySpec(ctx, deploy.MultiRequest{
				AppName: "shop", SourceDir: dir, CommitSHA: builtTag, ImageRepoBase: "shop", AllowBindMounts: true, LiveRoot: tc.liveRoot,
				Services: map[string]spec.Service{"web": {Port: 3000, Env: tc.env, Build: spec.Build{Type: spec.BuildDockerfile}, Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}}}},
			}, nil)
			must(t, err)
			if refused := errorsIsGained(out[0].Err); refused != tc.refused || (!refused && out[0].Err != nil) {
				t.Fatalf("outcome = %v, want refused %v", out[0].Err, tc.refused)
			}
			if got := mountsOf(t, db, "shop-web"); (got == 0) != tc.refused {
				t.Fatalf("stored mounts = %d, want refused %v", got, tc.refused)
			}
			if tc.refused && !strings.Contains(out[0].Err.Error(), `service "shop-web"`) {
				t.Fatalf("error does not name the service: %v", out[0].Err)
			}
			svc, err := db.GetDesiredService(ctx, "shop-web")
			must(t, err)
			if tc.env != nil && svc.Env["NODE_OPTIONS"] != own["NODE_OPTIONS"].Value {
				t.Fatalf("NODE_OPTIONS = %q, want the approved value", svc.Env["NODE_OPTIONS"])
			}
			lockAppName("shop-web")()
			lockRunKeys()()
		})
	}
}

func errorsIsGained(err error) bool {
	return err != nil && strings.Contains(err.Error(), deploy.ErrGainedMounts.Error())
}

// A push that is refused says which service and who can unblock it, on the response and the deploy record.
func TestGitPushFanout_GainedMountsRefusalIsVisible(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedScopeProject(t, db)
	must(t, db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-web", Image: "shop-web:1", Port: 3000}))
	must(t, db.UpdateServiceProject(ctx, "shop-web", "proj_s"))
	must(t, db.SetProjectEnvVars(ctx, "proj_s", map[string]string{"NODE_OPTIONS": preloadValue}))
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	p := deploy.New(builtImages{}, db, deploy.WithAppStore(db))
	p.SetPortAdmitter(rt)
	p.SetMountAdmitter(rt)
	rt.builder = p

	gs := store.GitSource{ServiceName: "shop-web", BindMountsApproved: true, Services: map[string]spec.Service{
		"web": {Port: 3000, Build: spec.Build{Type: spec.BuildDockerfile}, Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}}},
	}}
	failed, warnings, refusal := rt.deployServicesSpecFanout(ctx, "shop-web", "shop", "", gs, dir, builtTag, store.DeployAttemptSourceWebhook)
	want := deploy.GainedMountsFor("shop-web").Error()
	if failed != 1 || refusal != "" || !slices.Contains(warnings, want) {
		t.Fatalf("failed = %d, refusal = %q, warnings = %q", failed, refusal, warnings)
	}
	attempts, err := db.ListDeployAttempts(ctx, "shop-web")
	must(t, err)
	if len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusFailed || attempts[0].Error != want {
		t.Fatalf("attempts = %+v", attempts)
	}
	if strings.Contains(want, "NODE_OPTIONS") || strings.Contains(want, preloadValue) {
		t.Fatalf("refusal names env: %q", want)
	}
}

// The save holds the app's name lock, which the name admission of a secret file also wants.
func TestSpecDeploy_MountedNewServiceWithSecretFile(t *testing.T) {
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	must(t, err)
	p := deploy.New(builtImages{}, db, deploy.WithAppStore(db), deploy.WithSecretChecker(secrets.NewManager(db, mk)))
	p.SetNameAdmitter(rt)
	p.SetMountAdmitter(rt)
	done := make(chan []deploy.ServiceOutcome, 1)
	go func() {
		out, _ := p.DeploySpec(context.Background(), deploy.MultiRequest{
			AppName: "shop", ImageRepoBase: "shop", CommitSHA: "abc1234", AllowBindMounts: true,
			Services: map[string]spec.Service{"web": {
				Port: 3000, Build: spec.Build{Type: spec.BuildImage, Image: "nginx:1"},
				Volumes: []spec.Volume{{HostPath: "/srv/data", Path: "/data"}},
				Files:   []spec.File{{Path: "/etc/app.key", Content: "k", Secret: true}},
			}},
		}, nil)
		done <- out
	}()
	select {
	case out := <-done:
		if len(out) != 1 || out[0].Err != nil {
			t.Fatalf("outcomes = %+v", out)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the deploy waits for a lock it holds itself")
	}
}

func TestReplayHeldCompose_GainedMountsBesideRunKeys(t *testing.T) {
	ctx := context.Background()
	const mounted = "services:\n  web:\n    image: nginx:1\n    volumes:\n      - /srv/data:/data\n"
	for name, tc := range map[string]struct {
		env     string
		row     map[string]string
		project map[string]string
		refused bool
	}{
		"plain keys":       {env: "      LOG_LEVEL: debug\n", project: map[string]string{"LOG_LEVEL": "x"}},
		"file sets it":     {env: "      NODE_OPTIONS: --max-old-space-size=256\n"},
		"project key":      {project: map[string]string{"NODE_OPTIONS": preloadValue}, refused: true},
		"filled from app":  {env: "      NODE_OPTIONS: ${EXTRA}\n", row: map[string]string{"EXTRA": preloadValue}, refused: true},
		"key only on app":  {row: map[string]string{"NODE_OPTIONS": preloadValue}},
		"no env in either": {},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouterWithComposeSecrets(t)
			seedScopeProject(t, db)
			must(t, db.SaveApp(ctx, store.App{ID: "shop", Name: "shop", ProjectID: "proj_s"}))
			must(t, db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-web", AppID: "shop", Image: "nginx:1", Env: tc.row}))
			must(t, db.UpdateServiceProject(ctx, "shop-web", "proj_s"))
			must(t, db.SetProjectEnvVars(ctx, "proj_s", tc.project))
			body := mounted
			if tc.env != "" {
				body += "    environment:\n" + tc.env
			}
			err := rt.replayHeldCompose(ctx, "shop", "", deploy.HeldRequest{Kind: deploy.HeldKindCompose, Compose: body, AllowBindMounts: true})
			if errorsIsGained(err) != tc.refused || (!tc.refused && err != nil) {
				t.Fatalf("replay = %v, want refused %v", err, tc.refused)
			}
			if got := mountsOf(t, db, "shop-web"); (got == 0) != tc.refused {
				t.Fatalf("stored mounts = %d, want refused %v", got, tc.refused)
			}
		})
	}
}

func TestPublishHeldBuild_GainedMountsNeedRootBesideRunKeys(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		env     map[string]string
		ability string
		want    int
	}{
		"plain key": {map[string]string{"LOG_LEVEL": "debug"}, AbilityDeploy, http.StatusOK},
		"run key":   {map[string]string{"NODE_OPTIONS": preloadValue}, AbilityDeploy, http.StatusForbidden},
		"root":      {map[string]string{"NODE_OPTIONS": preloadValue}, AbilityRoot, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			rt, locks, _ := newLockRouter(t)
			const token = "publish-token" //nolint:gosec // fake fixture, not a real credential
			must(t, locks.SaveAPIToken(ctx, store.APIToken{ID: "pub", Name: "pub", TokenHash: hashToken(token), Abilities: []string{AbilityRead, tc.ability}}))
			must(t, locks.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_1", ServiceName: "web", Image: "web:2", Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now()}))
			must(t, locks.SaveHeldBuild(ctx, "dep_1", store.DesiredService{
				Name: "web", Image: "web:2", Port: 80, Env: tc.env, BindMounts: []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/data"}},
			}, time.Now()))

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/deploys/dep_1/publish", "", token))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if got := mountsOf(t, locks.DB, "web"); (got == 0) != (tc.want == http.StatusForbidden) {
				t.Fatalf("stored mounts = %d after status %d", got, rec.Code)
			}
		})
	}
}
