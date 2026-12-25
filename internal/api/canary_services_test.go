package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type canaryServiceBuilder struct {
	candidateFakeBuilder
	built chan deploy.Request
}

func (b canaryServiceBuilder) Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error) {
	b.built <- req
	return b.candidateFakeBuilder.Deploy(ctx, req, progress)
}

type canaryServicesFixture struct {
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
	sha    string
	built  chan deploy.Request
}

// newCanaryServicesFixture has the group "shop" whose service shop-web holds the repository that deploys web, api and cache.
func newCanaryServicesFixture(t *testing.T) canaryServicesFixture {
	t.Helper()
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: newDigest})
	f := canaryServicesFixture{rt: rt, db: db, cookie: cookie, sha: connectCandidateSource(t, rt, db, nil), built: make(chan deploy.Request, 4)}
	rt.builder = canaryServiceBuilder{candidateFakeBuilder{&fakeBuilder{}, nil}, f.built}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	if err := db.SaveApp(ctx, store.App{ID: "shop", Name: "shop", CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"web", "api", "cache", "extra"} {
		svc := store.DesiredService{Name: "shop-" + key, Image: "redis:7", Port: 80}
		if key == "web" || key == "api" {
			svc.Image = svc.Name + ":" + strings.Repeat("b", 40)
			svc.ImageID, svc.ImageIDRef = "sha256:live", svc.Image
		}
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceApp(ctx, svc.Name, "shop"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveGitSource(ctx, store.GitSource{
		ServiceName: "shop-web", RepoURL: "https://git.example.com/shop.git", Branch: "main", BuildType: spec.BuildDockerfile,
		Services: map[string]spec.Service{
			"web":   {Build: spec.Build{Type: spec.BuildDockerfile, BaseDirectory: "web"}},
			"api":   {Build: spec.Build{Type: spec.BuildDockerfile, BaseDirectory: "api"}},
			"cache": {Build: spec.Build{Type: spec.BuildImage, Image: "redis:7"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f canaryServicesFixture) call(t *testing.T, method, app, suffix, body string) (*httptest.ResponseRecorder, canaryResource) {
	t.Helper()
	rec := serve(f.rt, authedRequest(t, f.cookie, method, "/api/v1/apps/"+app+"/canary"+suffix, body))
	var out canaryResource
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (f canaryServicesFixture) wait(t *testing.T, app string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, busy := f.rt.runningCanaryBuild(app); !busy {
			return
		}
	}
	t.Fatal("the canary build did not finish")
}

func TestCanaryOfOneServiceLeavesItsSiblingsAlone(t *testing.T) {
	ctx := context.Background()
	f := newCanaryServicesFixture(t)
	before, err := f.db.GetDesiredService(ctx, "shop-web")
	if err != nil {
		t.Fatal(err)
	}
	if rec, _ := f.call(t, http.MethodPost, "shop-api", "", `{"ref":"next","weight":20}`); rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	f.wait(t, "shop-api")
	req := <-f.built
	if req.ServiceName != "shop-api" || req.Service.Build.BaseDirectory != "api" || req.ImageRepo != "shop-api" {
		t.Fatalf("built %s from %q as %s, want only the api service", req.ServiceName, req.Service.Build.BaseDirectory, req.ImageRepo)
	}
	c, ok, err := f.db.GetCanaryRelease(ctx, "shop-api")
	if err != nil || !ok || c.Image != "shop-api:"+f.sha || c.Weight != 20 {
		t.Fatalf("canary = %+v %v %v", c, ok, err)
	}
	if _, other, _ := f.db.GetCanaryRelease(ctx, "shop-web"); other || len(f.built) > 0 {
		t.Fatal("a sibling was built or got a canary")
	}

	_, state := f.call(t, http.MethodGet, "shop-web", "", "")
	got := map[string]canaryServiceResource{}
	for _, s := range state.Services {
		got[s.Service] = s
	}
	if state.GitRef != "main" || len(got) != 3 || !got["api"].Active || !got["web"].FromGit || got["cache"].FromGit || got["web"].Reason != "" {
		t.Fatalf("services = %+v, git ref %q", state.Services, state.GitRef)
	}

	if rec, _ := f.call(t, http.MethodPost, "shop-api", "/promote", ""); rec.Code != http.StatusOK {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if live, _ := f.db.GetDesiredService(ctx, "shop-api"); !strings.HasPrefix(live.Image, "shop-api:"+f.sha) {
		t.Fatalf("live image = %s", live.Image)
	}
	if after, _ := f.db.GetDesiredService(ctx, "shop-web"); after.Image != before.Image {
		t.Fatalf("sibling image moved to %s", after.Image)
	}
}

func TestCanaryOfOneServiceRefusals(t *testing.T) {
	ctx := context.Background()
	const plain = "canary-services-token" //nolint:gosec // fake fixture, not a real credential
	environment := func(protected bool, names ...string) func(*testing.T, canaryServicesFixture) {
		return func(t *testing.T, f canaryServicesFixture) {
			t.Helper()
			at := time.Now().UTC().Format(time.RFC3339)
			if err := f.db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: at}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env", ProjectID: "p1", Name: "env", Protected: protected, CreatedAt: at}); err != nil {
				t.Fatal(err)
			}
			for _, n := range names {
				if err := f.db.SetServiceEnvironment(ctx, n, "env"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, tc := range []struct {
		name, app string
		token     bool
		prepare   func(*testing.T, canaryServicesFixture)
		want      int
	}{
		{"no deploy access to the app that holds the repository", "shop-api", true, func(t *testing.T, f canaryServicesFixture) {
			t.Helper()
			if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_canary", Name: "ci", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityDeploy}, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			attachDoc(t, f.db, stmtDoc("Deny", `"deploy"`, `"app:shop-web"`), store.PrincipalTypeToken, "tok_canary")
		}, http.StatusForbidden},
		{"protected environment", "shop-api", false, environment(true, "shop-web", "shop-api"), http.StatusConflict},
		{"another environment than the repository", "shop-api", false, environment(false, "shop-api"), http.StatusBadRequest},
		{"frozen service", "shop-api", false, func(t *testing.T, f canaryServicesFixture) {
			t.Helper()
			if _, err := f.db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("shop-api"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "test"}}); err != nil {
				t.Fatal(err)
			}
		}, http.StatusConflict},
		{"two repositories deploy it", "shop-api", false, func(t *testing.T, f canaryServicesFixture) {
			t.Helper()
			if err := f.db.SaveGitSource(ctx, store.GitSource{
				ServiceName: "shop-extra", RepoURL: "https://git.example.com/other.git", Branch: "main", BuildType: spec.BuildDockerfile,
				Services: map[string]spec.Service{"api": {Build: spec.Build{Type: spec.BuildDockerfile}}},
			}); err != nil {
				t.Fatal(err)
			}
		}, http.StatusBadRequest},
		{"ready made image", "shop-cache", false, nil, http.StatusBadRequest},
		{"not in the repository", "shop-extra", false, nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCanaryServicesFixture(t)
			if tc.prepare != nil {
				tc.prepare(t, f)
			}
			rec := httptest.NewRecorder()
			if tc.token {
				f.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/apps/"+tc.app+"/canary", `{"ref":"main"}`, plain))
			} else {
				rec, _ = f.call(t, http.MethodPost, tc.app, "", `{"ref":"main"}`)
			}
			if rec.Code != tc.want {
				t.Fatalf("start = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
			if tc.token && strings.Contains(rec.Body.String(), "shop-web") {
				t.Fatalf("the refusal names the hidden app: %s", rec.Body)
			}
			if len(f.built) > 0 {
				t.Fatal("a refused canary was built")
			}
			if _, building := f.rt.runningCanaryBuild(tc.app); building {
				t.Fatal("a refused canary is being built")
			}
		})
	}
}

func TestSharedSourcePicksAdditionalAndComposeServices(t *testing.T) {
	extra := sharedGitSource{
		source: store.GitSource{ServiceName: "web", BuildType: spec.BuildDockerfile, AdditionalServices: map[string]store.GitSourceBuild{"jobs": {BuildType: spec.BuildRailpack, BuildPath: "jobs"}}},
		owner:  store.DesiredService{Name: "web"}, appName: "web",
	}
	from, deployed, _ := extra.pick(store.DesiredService{Name: "jobs"})
	if !deployed || from == nil || !from.shared() {
		t.Fatalf("additional service = %+v, %v", from, deployed)
	}
	if b, err := from.specBuild(t.TempDir()); err != nil || b.Type != spec.BuildRailpack || b.Path != "jobs" {
		t.Fatalf("build = %+v, %v", b, err)
	}
	if from, _, _ := extra.pick(store.DesiredService{Name: "web"}); from == nil || from.shared() {
		t.Fatalf("owner = %+v, want its own build", from)
	}

	stack := sharedGitSource{
		source: store.GitSource{ServiceName: "shop", Services: map[string]spec.Service{"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "compose.yml"}}}},
		owner:  store.DesiredService{Name: "shop"}, appName: "shop",
	}
	if from, _, _ := stack.pick(store.DesiredService{Name: "shop-api", Image: "shop-api:1", ImageIDRef: "shop-api:1"}); from == nil || from.key != "api" {
		t.Fatalf("compose service = %+v", from)
	}
	if from, deployed, why := stack.pick(store.DesiredService{Name: "shop-db", Image: "postgres:16"}); from != nil || !deployed || why == "" {
		t.Fatalf("compose image service = %+v %v %q", from, deployed, why)
	}
	if _, deployed, _ := stack.pick(store.DesiredService{Name: "shop"}); deployed {
		t.Fatal("the app that only holds the repository is not one of its services")
	}
}
