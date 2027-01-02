package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedCloneProject(t *testing.T, db *store.DB, project, env string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: project, Name: project, CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if env == "" {
		return
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: env, ProjectID: project, Name: "staging", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
}

func seedCloneService(t *testing.T, db *store.DB, svc store.DesiredService, project, env string) {
	t.Helper()
	ctx := context.Background()
	if svc.Image == "" {
		svc.Image, svc.Port = "nginx:1", 80
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, svc.Name, project); err != nil {
		t.Fatal(err)
	}
	if env != "" {
		if err := db.SetServiceEnvironment(ctx, svc.Name, env); err != nil {
			t.Fatal(err)
		}
	}
}

// seedSharedVolumeStack is compose app "shop": api owns the data volume, admin and worker read it.
func seedSharedVolumeStack(t *testing.T, db *store.DB) {
	t.Helper()
	seedCloneProject(t, db, "proj_1", "env_src")
	if err := db.SaveApp(context.Background(), store.App{ID: "shop", Name: "shop", CreatedAt: "2026-09-01T00:00:00Z", UpdatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	shared := store.ServiceVolume{Name: "app-shop-api-data", ContainerPath: "/data"}
	read := store.ServiceVolume{Name: shared.Name, ContainerPath: "/in", ReadOnly: true, Owner: "shop-api"}
	// One reader sorts before the owner and one after, so both clone orders are covered.
	for name, v := range map[string]store.ServiceVolume{"shop-admin": read, "shop-api": shared, "shop-worker": read} {
		seedCloneService(t, db, store.DesiredService{Name: name, AppID: "shop", Volumes: []store.ServiceVolume{v}}, "proj_1", "env_src")
	}
}

func onlyVolume(t *testing.T, db *store.DB, app string) (store.DesiredService, store.ServiceVolume) {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), app)
	if err != nil || len(svc.Volumes) != 1 {
		t.Fatalf("load %s: %v, %+v", app, err, svc)
	}
	return *svc, svc.Volumes[0]
}

func postClone(t *testing.T, rt *Router, cookie *http.Cookie, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
	return rec
}

func TestHandleEnvironmentClone_ComposeSharedVolume(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)

	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`); rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	app, err := db.GetAppByName(context.Background(), "shop-qa")
	if err != nil || app.ID != "shop-qa" || app.ProjectID != "proj_1" {
		t.Fatalf("new compose app = %+v, %v", app, err)
	}
	owner, got := onlyVolume(t, db, "shop-qa-api")
	want := store.ServiceVolume{Name: "app-shop-qa-api-data", ContainerPath: "/data"}
	if got != want || owner.AppID != "shop-qa" {
		t.Errorf("owner = %q in %q with %+v, want %+v in shop-qa", owner.Name, owner.AppID, got, want)
	}
	wantRead := store.ServiceVolume{Name: want.Name, ContainerPath: "/in", ReadOnly: true, Owner: "shop-qa-api"}
	for _, reader := range []string{"shop-qa-admin", "shop-qa-worker"} {
		svc, got := onlyVolume(t, db, reader)
		if got != wantRead || svc.AppID != "shop-qa" {
			t.Errorf("%s in %q volume = %+v, want %+v", reader, svc.AppID, got, wantRead)
		}
	}
	if _, src := onlyVolume(t, db, "shop-worker"); src.Name != "app-shop-api-data" || src.Owner != "shop-api" {
		t.Errorf("source reader changed: %+v", src)
	}
	all, err := db.ListDesiredServices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if other, clash := store.ServiceVolumeOwnerConflict(all, "shop-qa-api", want.Name); clash {
		t.Errorf("cloned owner reports %q as a collision", other)
	}
	if other, clash := store.ServiceVolumeOwnerConflict(all, "shop-api", "app-shop-api-data"); clash {
		t.Errorf("source owner now shares its volume with %q", other)
	}
}

func TestHandleEnvironmentClone_ComposeAppNameTaken(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)
	// Another team's app already holds the new compose app name; the clone must not join it.
	seedCloneProject(t, db, "proj_other", "")
	seedCloneService(t, db, store.DesiredService{Name: "shop-qa"}, "proj_other", "")

	rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(context.Background(), "shop-qa-api"); err == nil {
		t.Error("a member was cloned into a name another app holds")
	}
	if body := rec.Body.String(); !strings.Contains(body, "another environment name") || strings.Contains(body, "new_name") {
		t.Errorf("409 should point at the environment name, not new_name: %s", body)
	}
}

func TestHandleEnvironmentClone_RefusesVolumeOfAnotherTeam(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneProject(t, db, "proj_1", "env_src")
	seedCloneProject(t, db, "proj_other", "")
	seedCloneService(t, db, store.DesiredService{Name: "victim", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/data"}}}, "proj_other", "")
	// A record naming another team's volume without an owner keeps that name, so the store rule refuses it.
	seedCloneService(t, db, store.DesiredService{Name: "web", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/in"}}}, "proj_1", "env_src")

	rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(context.Background(), "web-qa"); err == nil {
		t.Error("clone saved with another team's volume")
	}
}

func TestHandleEnvironmentClone_OwnerFromAnotherAppNotFollowed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)
	// A member of another compose app claims shop-api as owner; it must not reach shop's volume or its copy.
	if err := db.SaveApp(context.Background(), store.App{ID: "blog", Name: "blog", CreatedAt: "2026-09-01T00:00:00Z", UpdatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	forged := store.ServiceVolume{Name: "app-shop-api-data", ContainerPath: "/in", ReadOnly: true, Owner: "shop-api"}
	seedCloneService(t, db, store.DesiredService{Name: "blog-web", AppID: "blog", Volumes: []store.ServiceVolume{forged}}, "proj_1", "env_src")

	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`); rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	svc, got := onlyVolume(t, db, "blog-qa-web")
	want := store.ServiceVolume{Name: "app-blog-qa-web-data", ContainerPath: "/in", ReadOnly: true}
	if got != want || svc.AppID != "blog-qa" {
		t.Errorf("blog copy in %q volume = %+v, want its own %+v", svc.AppID, got, want)
	}
}

func TestCloneApp_SharedVolumeReaderGetsOwnCopy(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)

	if rec := postClone(t, rt, cookie, "/api/v1/apps/shop-worker/clone", `{"new_name":"copy"}`); rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	want := store.ServiceVolume{Name: "app-copy-data", ContainerPath: "/in", ReadOnly: true}
	if _, got := onlyVolume(t, db, "copy"); got != want {
		t.Errorf("volume = %+v, want %+v", got, want)
	}
	if rec := postClone(t, rt, cookie, "/api/v1/apps/shop-api/clone", `{"new_name":"copy-api"}`); rec.Code != http.StatusCreated {
		t.Fatalf("owner duplicate status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if _, got := onlyVolume(t, db, "copy-api"); got.Name != "app-copy-api-data" || got.Owner != "" {
		t.Errorf("owner duplicate volume = %+v", got)
	}
}

func TestCloneApp_RefusesVolumeOfAnotherTeam(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneProject(t, db, "proj_1", "")
	seedCloneProject(t, db, "proj_other", "")
	seedCloneService(t, db, store.DesiredService{Name: "victim", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/data"}}}, "proj_other", "")
	seedCloneService(t, db, store.DesiredService{Name: "web", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/in"}}}, "proj_1", "")

	if rec := postClone(t, rt, cookie, "/api/v1/apps/web/clone", `{"new_name":"copy"}`); rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
}

func TestCloneServiceVolumes_CanaryKeepsSiblingVolume(t *testing.T) {
	read := store.ServiceVolume{Name: "app-shop-api-data", ContainerPath: "/in", ReadOnly: true, Owner: "shop-api"}
	own := store.ServiceVolume{Name: "app-shop-worker-cache", ContainerPath: "/cache", ReadOnly: true}
	got := cloneDesiredService(store.DesiredService{Name: "shop-worker", Volumes: []store.ServiceVolume{read, own}}, "shop-worker-canary", nil).Volumes
	want := []store.ServiceVolume{read, {Name: "app-shop-worker-canary-cache", ContainerPath: "/cache", ReadOnly: true}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("canary volumes = %+v, want %+v", got, want)
	}
}

func TestHandleEnvironmentClone_FailedCloneDropsNewComposeApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)
	seedCloneProject(t, db, "proj_other", "")
	seedCloneService(t, db, store.DesiredService{Name: "victim", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/data"}}}, "proj_other", "")
	// Its only member, cloned after shop, refuses on its volume, so no service joins the new compose app.
	if err := db.SaveApp(context.Background(), store.App{ID: "zine", Name: "zine", CreatedAt: "2026-09-01T00:00:00Z", UpdatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedCloneService(t, db, store.DesiredService{Name: "zine-web", AppID: "zine", Volumes: []store.ServiceVolume{{Name: "app-victim-data", ContainerPath: "/in"}}}, "proj_1", "env_src")

	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`); rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetAppByName(context.Background(), "zine-qa"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("empty compose app left behind: err = %v", err)
	}
	if _, err := db.GetAppByName(context.Background(), "shop-qa"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("compose app of rolled back members left behind: err = %v", err)
	}
	services, err := db.ListDesiredServices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, svc := range services {
		if strings.HasPrefix(svc.Name, "shop-qa") {
			t.Errorf("cloned app %q left behind", svc.Name)
		}
	}
	envs, err := db.ListEnvironmentsByProject(context.Background(), "proj_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(envs) != 1 {
		t.Errorf("environments = %d, want only the source", len(envs))
	}

	if err := db.DeleteDesiredService(context.Background(), "zine-web"); err != nil {
		t.Fatal(err)
	}
	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`); rec.Code != http.StatusCreated {
		t.Fatalf("retry status = %d; body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleEnvironmentClone_ComposeMemberKeepsServiceKey(t *testing.T) {
	for _, name := range []string{"other-api", "shop-qa-backend"} {
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		seedSharedVolumeStack(t, db)
		body := `{"new_environment_name":"qa","apps":[{"source_app":"shop-api","new_name":"` + name + `"}]}`
		rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "shop-qa-api") {
			t.Errorf("new_name %q: status = %d, body = %s, want 400 naming shop-qa-api", name, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleEnvironmentClone_NameLocksNeverNest(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)
	seedCloneProject(t, db, "proj_2", "env_two")
	if err := db.SaveApp(context.Background(), store.App{ID: "blog", Name: "blog", CreatedAt: "2026-09-01T00:00:00Z", UpdatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedCloneService(t, db, store.DesiredService{Name: "blog-web", AppID: "blog"}, "proj_2", "env_two")
	seedCloneService(t, db, store.DesiredService{Name: "solo"}, "proj_2", "env_two")
	seedCloneService(t, db, store.DesiredService{Name: "lone"}, "proj_1", "env_src")

	// cloneOneApp must not take the name lock its caller already holds.
	release := lockAppName("held-copy")
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = rt.cloneOneApp(context.Background(), store.DesiredService{Name: "lone", Image: "nginx:1", Port: 80}, "held-copy", clonedStack{}, "", nil, false)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cloneOneApp waited on a name lock its caller holds")
	}
	release()

	// Each clone renames a plain app onto the other's new compose app name.
	bodies := map[string]string{
		"/api/v1/environments/env_src/clone": `{"new_environment_name":"qa","apps":[{"source_app":"lone","new_name":"blog-qa"}]}`,
		"/api/v1/environments/env_two/clone": `{"new_environment_name":"qa","apps":[{"source_app":"solo","new_name":"shop-qa"}]}`,
	}
	var wg sync.WaitGroup
	for path, body := range bodies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		}()
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("crossing environment clones deadlocked")
	}
}

func TestHandleEnvironmentClonePreview_SuggestsNamesTheCloneCreates(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSharedVolumeStack(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/environments/env_src/clone/preview?new_environment_name=qa", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d; body = %s", rec.Code, rec.Body.String())
	}
	var got environmentClonePreviewResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Apps) != 3 {
		t.Fatalf("len(Apps) = %d, want 3", len(got.Apps))
	}
	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", `{"new_environment_name":"qa"}`); rec.Code != http.StatusCreated {
		t.Fatalf("clone status = %d; body = %s", rec.Code, rec.Body.String())
	}
	for _, a := range got.Apps {
		if want := "shop-qa-" + strings.TrimPrefix(a.SourceApp, "shop-"); a.SuggestedNewName != want {
			t.Errorf("%s suggested %q, want %q", a.SourceApp, a.SuggestedNewName, want)
		}
		if _, err := db.GetDesiredService(context.Background(), a.SuggestedNewName); err != nil {
			t.Errorf("suggested %q was not created: %v", a.SuggestedNewName, err)
		}
	}
}
