package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppProcessesScaleAndRetry(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000}); err != nil {
		t.Fatalf("save: %v", err)
	}
	procs := map[string]spec.Process{"worker": {Command: []string{"work"}}, "release": {Command: []string{"migrate"}}}
	if err := db.SaveServiceProcesses(ctx, "shop", "shop:v1", procs); err != nil {
		t.Fatalf("save processes: %v", err)
	}
	call := func(method, path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
	}
	call(http.MethodPut, "/api/v1/apps/shop/processes/worker", `{"replicas":4}`, http.StatusOK)
	call(http.MethodPut, "/api/v1/apps/shop/processes/release", `{"replicas":1}`, http.StatusNotFound)
	call(http.MethodPost, "/api/v1/apps/shop/processes/release/retry", "", http.StatusConflict)
	call(http.MethodGet, "/api/v1/apps/shop/processes", "", http.StatusOK)
	got, err := db.GetServiceProcesses(ctx, "shop")
	if err != nil || got["worker"].Replicas == nil || *got["worker"].Replicas != 4 {
		t.Fatalf("processes = %+v, %v", got, err)
	}
}

type controllerNudges struct{ names []string }

func (n *controllerNudges) Nudge()                      {}
func (n *controllerNudges) NudgeController(name string) { n.names = append(n.names, name) }

func TestRetryInterruptedPreDeployCommand(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "shop", Image: "shop:v1", Port: 3000, Hooks: &store.ServiceHooks{PreDeploy: "migrate"},
	}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := db.SavePreDeployContainerRun(ctx, store.PreDeployContainerRun{
		ContainerID: "c1", ServiceName: "shop", ReleaseID: "shop:v1", CommandHash: "h",
		Status: store.PreDeployInterrupted, StartedAt: time.Now(),
	}); err != nil {
		t.Fatalf("save run: %v", err)
	}
	call := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, ""))
		return rec
	}
	nudger := &controllerNudges{}
	rt.reconcileNudger = nudger
	const processes, retry = "/api/v1/apps/shop/processes", "/api/v1/apps/shop/processes/release/retry"
	if rec := call(http.MethodGet, processes); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"failed"`) {
		t.Fatalf("processes = %d %s, want the cut off command shown as failed", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodPost, retry); rec.Code != http.StatusAccepted {
		t.Fatalf("retry = %d %s, want accepted", rec.Code, rec.Body.String())
	}
	if len(nudger.names) != 1 || nudger.names[0] != application.ControllerName("shop") {
		t.Fatalf("nudged = %v, want the app's controller", nudger.names)
	}
	if rec := call(http.MethodGet, processes); strings.Contains(rec.Body.String(), `"release"`) {
		t.Fatalf("processes after retry = %s, want nothing waiting", rec.Body.String())
	}
	if rec := call(http.MethodPost, retry); rec.Code != http.StatusConflict {
		t.Fatalf("second retry = %d, want conflict", rec.Code)
	}
}

type processLister struct{ states []docker.ContainerState }

func (l processLister) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	if l.states == nil {
		return nil, errors.New("node unreachable")
	}
	var out []docker.ContainerState
	for _, s := range l.states {
		if strings.HasPrefix(s.Name, prefix) {
			out = append(out, s)
		}
	}
	return out, nil
}

func TestAppProcessesRunningCount(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000}); err != nil {
		t.Fatalf("save: %v", err)
	}
	three := 3
	if err := db.SaveServiceProcesses(ctx, "shop", "shop:v1", map[string]spec.Process{"worker": {Command: []string{"work"}, Replicas: &three}}); err != nil {
		t.Fatalf("save processes: %v", err)
	}
	get := func() string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/shop/processes", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Body.String()
	}
	rt.containers = processLister{states: []docker.ContainerState{
		{Name: "shop-abc12345", Running: true},
		{Name: "shop_p_worker-abc12345", Running: true},
		{Name: "shop_p_worker-abc12345-r1", Running: false},
		{Name: "shop-api_p_worker-abc12345", Running: true},
	}}
	if got := get(); !strings.Contains(got, `"replicas":1,"running":1`) || !strings.Contains(got, `"replicas":3,"running":1`) {
		t.Fatalf("processes = %s, want web 1/1 and worker 1/3", got)
	}
	rt.containers = processLister{}
	if got := get(); strings.Contains(got, `"running"`) || !strings.Contains(got, `"replicas":3`) {
		t.Fatalf("processes = %s, want no running count for an unreachable node", got)
	}
}
