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
}

func (f *externalFakeDocker) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return slices.Clone(f.states), nil
}

func (f *externalFakeDocker) InspectHostContainers(context.Context, func(string, string) bool) ([]docker.HostContainer, error) {
	var out []docker.HostContainer
	for _, c := range f.states {
		out = append(out, docker.HostContainer{
			ID: c.ID, Name: c.Name, Image: c.Image, State: "exited", ComposeProject: "blog", ComposeService: docker.ComposeService(c.Labels),
			Mounts: []docker.HostMount{{Type: "bind", Source: "/volume1/blog", Target: "/config"}},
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
