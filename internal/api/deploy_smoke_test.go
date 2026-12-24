package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const smokePath = "/api/v1/apps/web/smoke-checks"

func TestSmokeChecks_PutValidatesAndResolves(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	put := func(body string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, smokePath, body))
	}
	for name, body := range map[string]string{
		"full url":        `{"enabled":true,"checks":[{"path":"http://10.0.0.1/"}]}`,
		"on without path": `{"enabled":true,"checks":[]}`,
		"bad action":      `{"checks":[{"path":"/a"}],"on_failure":"delete"}`,
		"zero attempts":   `{"checks":[{"path":"/a"}],"attempts":0}`,
		"long timeout":    `{"checks":[{"path":"/a"}],"timeout":"10m"}`,
		"bad timeout":     `{"checks":[{"path":"/a"}],"timeout":"soon"}`,
	} {
		if rec := put(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	rec := put(`{"enabled":true,"checks":[{"path":"/health"}],"on_failure":"rollback","attempts":2,"timeout":"2s"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	rec = serve(rt, authedRequest(t, cookie, http.MethodGet, smokePath, ""))
	var got smokeChecksResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.OnFailure != store.SmokeOnFailureRollback || got.Checks[0].Status != "200-399" || got.Effective.Attempts != 2 || got.Effective.Timeout != "2s" {
		t.Errorf("smoke checks = %+v", got)
	}

	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if rec := put(`{"enabled":true,"checks":[{"path":"/health"}]}`); rec.Code != http.StatusConflict {
		t.Errorf("PUT without a port = %d, want 409", rec.Code)
	}
}

func TestSmokeChecks_ReadOnlyUserCannotChangeOrRun(t *testing.T) {
	rt, db, _ := newGateRouter(t)
	u := storeUserWithAbilitiesForTest(t, db, "smoke-viewer@example.com", []string{AbilityRead})
	viewer := sessionCookieForTest(t, rt, u.ID)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, smokePath, http.StatusOK},
		{http.MethodPut, smokePath, http.StatusForbidden},
		{http.MethodPost, smokePath + "/run", http.StatusForbidden},
	} {
		if rec := serve(rt, authedRequest(t, viewer, tc.method, tc.path, `{}`)); rec.Code != tc.want {
			t.Errorf("%s %s = %d %s, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

func TestDeploySmoke_StateAndForeignDeploy(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	ctx := context.Background()
	seedTarget(t, db, store.DeployAttempt{ID: "dep_1", Image: "nginx:1"})
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	seedTarget(t, db, store.DeployAttempt{ID: "dep_other", ServiceName: "other", Image: "nginx:1"})
	state := func() string {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/latest/smoke", ""))
		var out deploySmokeResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil || out.DeployID != "dep_1" {
			t.Fatalf("GET smoke = %d %s", rec.Code, rec.Body.String())
		}
		return out.State
	}
	if got := state(); got != smokeStateOff {
		t.Errorf("without checks = %q, want off", got)
	}
	if err := db.SaveDeploySmokeSettings(ctx, store.DeploySmokeSettings{ServiceName: "web", Enabled: true, OnFailure: store.SmokeOnFailureNotify, Checks: []store.SmokeCheck{{Path: "/", Status: "200"}}}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != smokeStatePending {
		t.Errorf("before the cutover = %q, want pending", got)
	}
	if err := db.RecordGateEvent(ctx, store.DeployGateEvent{DeployAttemptID: "dep_1", ServiceName: "web", Phase: deploysafety.PhaseCutover, Status: deploysafety.StatusPassed, At: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != smokeStateNone {
		t.Errorf("live before the checks were on = %q, want none", got)
	}
	if _, err := db.RecordSmokeRun(ctx, store.DeploySmokeRun{DeployAttemptID: "dep_1", ServiceName: "web", Trigger: store.SmokeTriggerAuto, Status: store.SmokeFailed, FinishedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != store.SmokeFailed {
		t.Errorf("after the verdict = %q, want failed", got)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/dep_other/smoke", "")); rec.Code != http.StatusNotFound {
		t.Errorf("another app's deploy = %d, want 404", rec.Code)
	}
}

func TestDeploySmoke_StoppedWatchIsNeverPending(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	ctx := context.Background()
	seedTarget(t, db, store.DeployAttempt{ID: "dep_1", Image: "nginx:1"})
	if err := db.SaveDeploySmokeSettings(ctx, store.DeploySmokeSettings{ServiceName: "web", Enabled: true, OnFailure: store.SmokeOnFailureRollback, Checks: []store.SmokeCheck{{Path: "/", Status: "200"}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Second)
	for _, step := range []struct{ phase, status, want string }{
		{deploysafety.PhaseCutover, deploysafety.StatusPassed, smokeStatePending},
		{deploysafety.PhaseWatch, deploysafety.StatusStopped, smokeStateNone},
	} {
		if err := db.RecordGateEvent(ctx, store.DeployGateEvent{DeployAttemptID: "dep_1", ServiceName: "web", Phase: step.phase, Status: step.status, At: at}); err != nil {
			t.Fatal(err)
		}
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/dep_1/smoke", ""))
		var out deploySmokeResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.State != step.want {
			t.Errorf("after %s %s = %d %s, want %s", step.phase, step.status, rec.Code, rec.Body.String(), step.want)
		}
	}
}

func TestSmokeChecks_ManualRunNeverRollsBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	rt, db, cookie := newGateRouter(t)
	run := func() *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, smokePath+"/run", ""))
	}
	if rec := run(); rec.Code != http.StatusNotImplemented {
		t.Errorf("without a runtime = %d, want 501", rec.Code)
	}
	WithExecRuntime(func(string) (docker.Runtime, error) {
		return &fakeExecAppRuntime{inspectState: &docker.ContainerState{
			ID: "c1", Running: true, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: containerPort(t, srv)}},
		}}, nil
	})(rt)
	if rec := run(); rec.Code != http.StatusConflict {
		t.Errorf("without a path = %d, want 409", rec.Code)
	}
	ctx := context.Background()
	seedTarget(t, db, store.DeployAttempt{ID: "dep_1", Image: "nginx:1"})
	if err := db.SaveDeploySmokeSettings(ctx, store.DeploySmokeSettings{ServiceName: "web", Enabled: true, OnFailure: store.SmokeOnFailureRollback, Checks: []store.SmokeCheck{{Path: "/", Status: "200"}}}); err != nil {
		t.Fatal(err)
	}
	rec := run()
	var out smokeManualRunResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
	if out.DeployID != "dep_1" || out.Run.Status != store.SmokeFailed || !strings.Contains(out.Run.Results[0].Error, "returned 500") {
		t.Errorf("run = %+v", out)
	}
	attempts, err := db.ListDeployAttempts(ctx, "web")
	if err != nil || len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusSucceeded {
		t.Errorf("attempts = %+v, %v, want the deploy untouched", attempts, err)
	}
}
