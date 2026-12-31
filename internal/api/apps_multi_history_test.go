package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// trackedBuilder drives TrackService the way deploy.Pipeline does; fail names the key that fails.
type trackedBuilder struct {
	*fakeBuilder
	fail   string
	during func(key string, tr deploy.ServiceTrack)
}

func (b *trackedBuilder) DeploySpec(ctx context.Context, req deploy.MultiRequest, _ func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	var out []deploy.ServiceOutcome
	for key, svc := range req.Services {
		o := deploy.ServiceOutcome{ServiceKey: key, ServiceName: req.AppName + "-" + key, Image: "img"}
		tr := req.TrackService(ctx, deploy.Request{ServiceName: o.ServiceName, Service: svc, CommitSHA: req.CommitSHA, ImageRepo: req.ImageRepoBase + "-" + key})
		tr.Progress(build.ProgressEvent{Step: "build", Log: "building " + key})
		if b.during != nil {
			b.during(key, tr)
		}
		if key == b.fail {
			o.Err = errors.New("build broke")
		}
		tr.Finish(o.Err)
		out = append(out, o)
	}
	return out, nil
}

func TestHandleDeploySpec_RecordsEachService(t *testing.T) {
	var db *store.DB
	running := map[string]string{}
	builder := &trackedBuilder{fakeBuilder: &fakeBuilder{}, fail: "worker"}
	builder.during = func(key string, tr deploy.ServiceTrack) {
		a, err := db.GetDeployAttempt(context.Background(), tr.AttemptID)
		if err != nil {
			t.Fatalf("%s has no row while it deploys: %v", key, err)
		}
		running[key] = a.Status
	}
	rt, d := newTestRouterWithBuilderAndSecrets(t, builder, newFakeFetch("/tmp/checkout", nil), &fakeSecretSetter{})
	db = d
	cookie := loginTestSession(t, rt, db)
	body := `{"repo_url":"https://example.com/org/app.git","ref":"main","services":{
		"web":{"build":{"type":"dockerfile"},"port":3000,"env":{"MODE":{"value":"prod"},"API_KEY":{"secret":true,"value":"sk-abc"}}},
		"worker":{"build":{"type":"dockerfile"}},
		"cache":{"build":{"type":"image","image":"redis:8"},"port":6379}}}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/shop/deploy-spec", body))
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	for key, want := range map[string]struct{ status, image string }{
		"web":    {store.DeployAttemptStatusSucceeded, "shop-web:"},
		"worker": {store.DeployAttemptStatusFailed, "shop-worker:"},
		"cache":  {store.DeployAttemptStatusSucceeded, "redis:8"},
	} {
		list, err := db.ListDeployAttempts(context.Background(), "shop-"+key)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s attempts = %+v, %v; want one", key, list, err)
		}
		a := list[0]
		if running[key] != store.DeployAttemptStatusRunning || a.Status != want.status || !strings.HasPrefix(a.Image, want.image) || a.FinishedAt == nil {
			t.Errorf("%s = %s then %s, image %q; want running then %s, image %q", key, running[key], a.Status, a.Image, want.status, want.image)
		}
		if (a.Error != "") != (key == "worker") {
			t.Errorf("%s error = %q", key, a.Error)
		}
		if raw, _ := json.Marshal(a); strings.Contains(string(raw), "sk-abc") {
			t.Errorf("%s history holds a secret value", key)
		}
	}
}

// A git-source fan-out is followed only through these rows, so each service needs its own.
func TestDeployServicesSpecFanout_RecordsEachService(t *testing.T) {
	builder := &trackedBuilder{fakeBuilder: &fakeBuilder{}, fail: "worker"}
	rt, db := newTestRouterWithBuilderAndSecrets(t, builder, newFakeFetch("/tmp/checkout", nil), &fakeSecretSetter{})
	gs := store.GitSource{ServiceName: "shop", Services: map[string]spec.Service{
		"api":    {Port: 3000, Build: spec.Build{Type: spec.BuildDockerfile}},
		"worker": {Build: spec.Build{Type: spec.BuildDockerfile}},
	}}
	failed, _, refusal := rt.deployServicesSpecFanout(context.Background(), "shop", "shop", "", gs, t.TempDir(), "abc1234", store.DeployAttemptSourceManual)
	if failed != 1 || refusal != "" {
		t.Fatalf("failed = %d, refusal = %q", failed, refusal)
	}
	for name, want := range map[string]string{"shop-api": store.DeployAttemptStatusSucceeded, "shop-worker": store.DeployAttemptStatusFailed} {
		list, err := db.ListDeployAttempts(context.Background(), name)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s attempts = %+v, %v; want one", name, list, err)
		}
		if list[0].Status != want || list[0].Source != store.DeployAttemptSourceManual {
			t.Errorf("%s = %s from %s, want %s", name, list[0].Status, list[0].Source, want)
		}
	}
}

func seedLeftoverAttempt(t *testing.T, db *store.DB, name string) {
	t.Helper()
	if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
		ID: "att-" + name, ServiceName: name, Image: name + ":1", Status: store.DeployAttemptStatusFailed, StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

func attemptCount(t *testing.T, db *store.DB, name string) int {
	t.Helper()
	list, err := db.ListDeployAttempts(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestDeployHistory_ClearedWhenNameIsFreed(t *testing.T) {
	ctx := context.Background()
	file := &compose.File{Services: map[string]compose.Service{"web": {}}}
	for name, tc := range map[string]struct {
		seed func(t *testing.T, rt *Router, db *store.DB)
		run  func(rt *Router, r *http.Request) error
		want int
	}{
		"create takes the name": {
			run: func(rt *Router, _ *http.Request) error { return rt.appNameFree(ctx, "shop-web") },
		},
		"deploy spec takes the name": {
			run: func(rt *Router, r *http.Request) error {
				return rt.checkFinalServiceNames(r, "shop", []string{"shop-web"})
			},
		},
		"push fan-out takes the name": {
			run: func(rt *Router, _ *http.Request) error { return rt.claimFanoutName(ctx, "shop", "shop-web") },
		},
		"compose stack takes the name": {
			run: func(rt *Router, r *http.Request) error {
				if rec := httptest.NewRecorder(); !rt.admitComposeNamespaces(rec, r, "shop", nil, file, false) {
					return errors.New(rec.Body.String())
				}
				return nil
			},
		},
		"running deploy keeps its row": {
			run:  func(rt *Router, _ *http.Request) error { return rt.AdmitNewServiceName(ctx, "shop-web") },
			want: 1,
		},
		"in-flight deploy keeps its rows": {
			seed: func(t *testing.T, _ *Router, db *store.DB) {
				if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "live", ServiceName: "shop-web", Image: "shop-web:2", Status: store.DeployAttemptStatusRunning, StartedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			},
			run:  func(rt *Router, _ *http.Request) error { return rt.claimFanoutName(ctx, "shop", "shop-web") },
			want: 2,
		},
		"static site is removed": {
			seed: func(t *testing.T, rt *Router, db *store.DB) { seedStaticSite(t, db, rt.staticRootDir, "shop-web") },
			run:  func(rt *Router, _ *http.Request) error { return rt.removeStaticSite(ctx, "shop-web") },
		},
		"static site removed under a live app": {
			seed: func(t *testing.T, rt *Router, db *store.DB) {
				seedStaticSite(t, db, rt.staticRootDir, "shop-web")
				seedApp(t, db, "shop-web")
			},
			run:  func(rt *Router, _ *http.Request) error { return rt.removeStaticSite(ctx, "shop-web") },
			want: 1,
		},
		"redeploy of an own static site": {
			seed: func(t *testing.T, rt *Router, db *store.DB) { seedStaticSite(t, db, rt.staticRootDir, "shop-web") },
			run: func(rt *Router, r *http.Request) error {
				return rt.checkFinalServiceNames(r, "shop", []string{"shop-web"})
			},
			want: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.staticRootDir = t.TempDir()
			cookie := loginTestSession(t, rt, db)
			if tc.seed != nil {
				tc.seed(t, rt, db)
			}
			seedLeftoverAttempt(t, db, "shop-web")
			if err := tc.run(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/shop/deploy-spec", "")); err != nil {
				t.Fatal(err)
			}
			if got := attemptCount(t, db, "shop-web"); got != tc.want {
				t.Fatalf("rows = %d, want %d", got, tc.want)
			}
		})
	}
}

// A static service has no app row, so the group that can have deployed it decides who may replace it.
func TestDeploySpec_CannotReplaceAnotherTeamsStaticSite(t *testing.T) {
	const site = appA + "-docs"
	body := `{"repo_url":"https://example.com/r.git","ref":"main","services":{"docs":{"build":{"type":"static"}}}}`
	for name, tc := range map[string]struct {
		groupProject string
		want         int
	}{
		"own site":          {projA, http.StatusCreated},
		"another team":      {projB, http.StatusConflict},
		"no group recorded": {"", http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			builder := &fakeBuilder{}
			f.rt.builder, f.rt.fetch = builder, newFakeFetch("/tmp/checkout", nil).fetch
			seedStaticSite(t, f.db, t.TempDir(), site)
			ownStaticSite(t, f.db, site, appA)
			if tc.groupProject != "" {
				if err := f.db.SaveApp(context.Background(), store.App{ID: appA, Name: appA, ProjectID: tc.groupProject, CreatedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
			}
			code, got := teamDo(t, f.rt, http.MethodPost, "/api/v1/apps/"+appA+"/deploy-spec", body, withCookie(f.cookies[store.TeamRoleDeveloper]))
			if code != tc.want {
				t.Fatalf("deploy = %d %s, want %d", code, got, tc.want)
			}
			if err := f.rt.appNameFree(context.Background(), site); !errors.Is(err, errAppNameTaken) {
				t.Errorf("a new app could take the site's name: %v", err)
			}
		})
	}
}

func TestStaticSiteForeign_PushActsForItsProject(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	seedStaticSite(t, f.db, t.TempDir(), "a-b-c")
	for id, project := range map[string]string{"a": projA, "a-b": projB} {
		if err := f.db.SaveApp(ctx, store.App{ID: id, Name: id, ProjectID: project, CreatedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.rt.claimFanoutName(ctx, "a", "a-b-c"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("push from a over a site a-b may own = %v, want a name conflict", err)
	}
}
