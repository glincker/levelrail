package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// externalFakeDocker holds one compose stack another tool created. Any call other than a
// read, start or stop hits the nil Runtime and panics.
type externalFakeDocker struct {
	docker.Runtime
	states []docker.ContainerState
	order  []string
	mounts []docker.HostMount
	rm     bool
}

func (f *externalFakeDocker) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return slices.Clone(f.states), nil
}

func (f *externalFakeDocker) InspectHostContainers(context.Context, func(string, string) bool) ([]docker.HostContainer, error) {
	var out []docker.HostContainer
	for _, c := range f.states {
		out = append(out, docker.HostContainer{
			ID: c.ID, Name: c.Name, Image: c.Image, State: "exited", ComposeProject: "blog", ComposeService: docker.ComposeService(c.Labels), AutoRemove: f.rm,
			Mounts: append([]docker.HostMount{{Type: "bind", Source: "/volume1/blog", Target: "/config"}}, f.mounts...),
		})
	}
	return out, nil
}

func (f *externalFakeDocker) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	return &docker.ExitState{}, nil
}

func (f *externalFakeDocker) TailLogs(_ context.Context, id string, _ int) (string, error) {
	return "log of " + id, nil
}

func (f *externalFakeDocker) set(id string, running bool) error {
	for i := range f.states {
		if f.states[i].ID == id {
			f.states[i].Running = running
			f.order = append(f.order, id)
		}
	}
	return nil
}

func (f *externalFakeDocker) Start(_ context.Context, id string) error { return f.set(id, true) }

func (f *externalFakeDocker) Stop(_ context.Context, id string, _ time.Duration) error {
	return f.set(id, false)
}

func newExternalAppRouter(t *testing.T) (*Router, *store.DB, *externalFakeDocker, *fakeOrphanedContainerManager) {
	t.Helper()
	compose := func(service string) map[string]string {
		return map[string]string{"com.docker.compose.project": "blog", "com.docker.compose.service": service}
	}
	fake := &externalFakeDocker{states: []docker.ContainerState{
		{ID: "web", Name: "blog-app-1", Image: "ghost:5", Labels: compose("app")},
		{ID: "db", Name: "blog-db-1", Image: "mysql:8", Labels: compose("db")},
	}}
	mgr := &fakeOrphanedContainerManager{}
	rt, db := newTestRouterWithOrphanedContainers(t, fake, mgr)
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	return rt, db, fake, mgr
}

func TestExternalAppLifecycle(t *testing.T) {
	rt, db, fake, mgr := newExternalAppRouter(t)
	cookie := loginTestSession(t, rt, db)
	call := func(method, path, body string, want int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	app := func(body string) externalAppResource {
		t.Helper()
		var out externalAppResource
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	call(http.MethodPost, "/api/v1/migration/adopt/in-place", `{"apply":true,"name":"blog-app-1"}`, http.StatusOK)
	if len(fake.order) != 0 {
		t.Fatalf("claiming changed containers: %v", fake.order)
	}
	if got := app(call(http.MethodGet, "/api/v1/external-apps/blog", "", http.StatusOK)); got.Status != externalStopped || len(got.Containers) != 2 {
		t.Fatalf("claimed stack = %+v", got)
	}
	if got := app(call(http.MethodPost, "/api/v1/external-apps/blog/start", "", http.StatusOK)); got.Status != externalRunning {
		t.Fatalf("started = %+v", got)
	}
	call(http.MethodPost, "/api/v1/external-apps/blog/stop", "", http.StatusOK)
	if want := []string{"db", "web", "web", "db"}; !slices.Equal(fake.order, want) {
		t.Fatalf("order = %v, want the database up first and down last %v", fake.order, want)
	}
	if got := call(http.MethodGet, "/api/v1/external-apps/blog/logs?container=blog-db-1", "", http.StatusOK); !strings.Contains(got, "log of db") {
		t.Fatalf("logs = %s", got)
	}
	call(http.MethodGet, "/api/v1/external-apps/blog/logs?container=someone-else", "", http.StatusNotFound)

	for _, verb := range []string{"stop", "remove"} {
		call(http.MethodPost, "/api/v1/system/containers/blog-app-1/"+verb, "", http.StatusConflict)
	}
	call(http.MethodDelete, "/api/v1/external-apps/blog", "", http.StatusNoContent)
	call(http.MethodGet, "/api/v1/external-apps/blog", "", http.StatusNotFound)
	if len(fake.states) != 2 || len(fake.order) != 4 || len(mgr.removed)+len(mgr.stopped) != 0 {
		t.Fatalf("release touched containers: %v, removed %v", fake.order, mgr.removed)
	}
}

func setSelf(t *testing.T, s docker.Self) {
	t.Helper()
	was := readSelf
	readSelf = func() docker.Self { return s }
	t.Cleanup(func() { readSelf = was })
}

func TestExternalAppNeverTouchesTheControlPlane(t *testing.T) {
	const claim = "/api/v1/migration/adopt/in-place"
	socket := []docker.HostMount{{Type: "bind", Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"}}
	for name, tc := range map[string]struct {
		self   docker.Self
		mounts []docker.HostMount
		status int
		listed bool
	}{
		"own container is in the stack":          {docker.Self{ID: "db", InContainer: true}, nil, http.StatusConflict, false},
		"own container unknown, has socket":      {docker.Self{InContainer: true}, socket, http.StatusConflict, true},
		"own container unknown, no socket":       {docker.Self{InContainer: true}, nil, http.StatusOK, true},
		"control plane runs outside a container": {docker.Self{}, socket, http.StatusOK, true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, fake, mgr := newExternalAppRouter(t)
			setSelf(t, tc.self)
			fake.mounts = tc.mounts
			cookie := loginTestSession(t, rt, db)
			call := func(method, path, body string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
				return rec
			}
			if rec := call(http.MethodGet, "/api/v1/migration/adopt/discovery", ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "compose:blog") != tc.listed {
				t.Errorf("discovery = %d %s, want listed %v", rec.Code, rec.Body.String(), tc.listed)
			}
			if rec := call(http.MethodPost, claim, `{"apply":true,"name":"blog"}`); rec.Code != tc.status {
				t.Errorf("claim = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			// The unclaimed container's own stop and remove are guarded the same way.
			if err := db.DeleteExternalApp(context.Background(), "blog"); err != nil && tc.status == http.StatusOK {
				t.Fatal(err)
			}
			for _, verb := range []string{"stop", "remove"} {
				if rec := call(http.MethodPost, "/api/v1/system/containers/blog-app-1/"+verb, ""); rec.Code != tc.status {
					t.Errorf("container %s = %d, want %d: %s", verb, rec.Code, tc.status, rec.Body.String())
				}
			}
			if changed := len(mgr.stopped)+len(mgr.removed) > 0; changed != (tc.status == http.StatusOK) {
				t.Errorf("container changed = %v: %v %v", changed, mgr.stopped, mgr.removed)
			}
			// Claiming everything must skip the same stack.
			call(http.MethodPost, claim, `{"apply":true}`)
			if _, err := db.GetExternalApp(context.Background(), "blog"); (err == nil) != (tc.status == http.StatusOK) {
				t.Errorf("record after claim: %v", err)
			}
			// A record made before this check existed must not allow a stop either.
			if err := db.PutExternalApp(context.Background(), store.ExternalApp{Name: "blog", ComposeProject: "blog", Record: "{}"}); err != nil {
				t.Fatal(err)
			}
			fake.states[0].Running = true
			rec := call(http.MethodPost, "/api/v1/external-apps/blog/stop", "")
			if rec.Code != tc.status || fake.states[0].Running != (tc.status != http.StatusOK) {
				t.Errorf("stop = %d, want %d: %s, order %v", rec.Code, tc.status, rec.Body.String(), fake.order)
			}
		})
	}
}

func TestExternalAppsNeedAnInstanceAdmin(t *testing.T) {
	rt, db, fake, _ := newExternalAppRouter(t)
	if err := db.PutExternalApp(context.Background(), store.ExternalApp{Name: "blog", ComposeProject: "blog", Record: "{}"}); err != nil {
		t.Fatal(err)
	}
	write := seedMatrixToken(t, db, "writer", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	agent := "agent-plain-token"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken(agent), Abilities: []string{AbilityRoot}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	send := func(token, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	for who, token := range map[string]string{"write token": write, "root agent": agent} {
		for _, route := range []string{
			"GET /api/v1/external-apps", "GET /api/v1/external-apps/blog", "GET /api/v1/external-apps/blog/logs",
			"POST /api/v1/external-apps/blog/start", "POST /api/v1/external-apps/blog/stop",
			"PUT /api/v1/external-apps/blog/project", "DELETE /api/v1/external-apps/blog",
		} {
			method, path, _ := strings.Cut(route, " ")
			if rec := send(token, method, path); rec.Code != http.StatusForbidden && rec.Code != http.StatusAccepted {
				t.Errorf("%s: %s = %d, want refused", who, route, rec.Code)
			}
		}
		if rec := send(token, http.MethodPost, "/api/v1/system/containers/blog-app-1/claim"); strings.Contains(rec.Body.String(), "/config") {
			t.Errorf("%s: claim names host mounts: %s", who, rec.Body.String())
		}
	}
	if _, err := db.GetExternalApp(context.Background(), "blog"); err != nil || len(fake.order) != 0 {
		t.Fatalf("a refused caller changed something: %v, %v", err, fake.order)
	}
}

func TestClaimContainerKeepsItInPlace(t *testing.T) {
	rt, db, fake, mgr := newExternalAppRouter(t)
	cookie := loginTestSession(t, rt, db)
	claim := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/system/containers/blog-app-1/claim", body))
		return rec
	}
	if rec := claim(`{"name":"copy"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("claim with a name = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if rec := claim(""); rec.Code != http.StatusOK {
		t.Fatalf("claim = %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetExternalApp(context.Background(), "blog"); err != nil {
		t.Fatalf("external app not recorded: %v", err)
	}
	apps, err := db.ListDesiredServices(context.Background())
	if err != nil || len(apps) != 0 || len(fake.order) != 0 || len(mgr.stopped)+len(mgr.removed) != 0 {
		t.Fatalf("claim must only record: apps %v, changes %v, %v", apps, fake.order, err)
	}
}

func TestExternalAppRestartNeedsConfirmAndSparesAutoRemove(t *testing.T) {
	rt, db, fake, _ := newExternalAppRouter(t)
	cookie := loginTestSession(t, rt, db)
	call := func(path, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", path, body, rec.Code, want, rec.Body.String())
		}
	}
	call("/api/v1/system/containers/blog-app-1/claim", "", http.StatusOK)
	for i := range fake.states {
		fake.states[i].Running = true
	}
	call("/api/v1/external-apps/blog/restart", "", http.StatusBadRequest)
	fake.rm = true
	call("/api/v1/external-apps/blog/restart", `{"confirm":true}`, http.StatusConflict)
	call("/api/v1/external-apps/blog/stop", "", http.StatusConflict)
	if len(fake.order) != 0 {
		t.Fatalf("a --rm stack was touched: %v", fake.order)
	}
	fake.rm = false
	call("/api/v1/external-apps/blog/restart", `{"confirm":true}`, http.StatusOK)
}
