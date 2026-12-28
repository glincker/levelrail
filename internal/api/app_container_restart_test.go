package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type restartRecordingRuntime struct {
	fakeExecAppRuntime
	stopped, started []string
}

func (f *restartRecordingRuntime) Stop(_ context.Context, id string, _ time.Duration) error {
	f.stopped = append(f.stopped, id)
	return nil
}

func (f *restartRecordingRuntime) Start(_ context.Context, id string) error {
	f.started = append(f.started, id)
	return nil
}

func TestHandleRestartAppContainer(t *testing.T) {
	t.Parallel()
	name := application.ContainerName("web", "levelrail/web:1", "")
	other := application.ContainerName("web-api", "levelrail/web:1", "")
	cases := []struct {
		title, ref string
		sidecar    bool
		locked     bool
		running    bool
		want       int
	}{
		{title: "owned by name", ref: name, running: true, want: http.StatusOK},
		{title: "owned by short id", ref: "0123456789ab", running: true, want: http.StatusOK},
		{title: "another app's container", ref: other, running: true, want: http.StatusNotFound},
		{title: "stopped instance", ref: name, want: http.StatusConflict},
		{title: "locked app", ref: name, running: true, locked: true, want: http.StatusLocked},
		{title: "sidecars", ref: name, running: true, sidecar: true, want: http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			fake := &restartRecordingRuntime{}
			fake.listByPrefixResult = []docker.ContainerState{
				{ID: "0123456789abcdef", Name: name, Running: tc.running},
				{ID: "fedcba9876543210", Name: other, Running: tc.running},
			}
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
			svc := store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}
			if tc.sidecar {
				svc.Sidecars = []spec.Sidecar{{Name: "proxy", Image: "proxy:1"}}
			}
			if err := db.SaveDesiredService(context.Background(), svc); err != nil {
				t.Fatal(err)
			}
			if tc.locked {
				protectForTest(t, db, "web")
			}
			cookie := loginTestSession(t, rt, db)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/containers/"+tc.ref+"/restart", ""))
			if rec.Code != tc.want {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
			wantCalls := 0
			if tc.want == http.StatusOK {
				wantCalls = 1
			}
			if len(fake.stopped) != wantCalls || len(fake.started) != wantCalls {
				t.Errorf("stopped %v started %v, want %d each", fake.stopped, fake.started, wantCalls)
			}
		})
	}
}

func TestRestartAppContainerBudgetCountsReadyCurrentRelease(t *testing.T) {
	t.Parallel()
	current := application.ContainerName("web", "levelrail/web:1", "")
	old := application.ContainerName("web", "levelrail/web:0", "")
	cases := []struct {
		title, ref, peerHealth, peerName string
		want                             int
	}{
		{"healthy peer", current, "healthy", current + "-r1", http.StatusOK},
		{"unhealthy peer", current, "unhealthy", current + "-r1", http.StatusConflict},
		{"peer of an old release", current, "healthy", old + "-r1", http.StatusConflict},
		{"stuck target", current + "-r1", "unhealthy", current + "-r1", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.title, func(t *testing.T) {
			t.Parallel()
			fake := &restartRecordingRuntime{}
			fake.listByPrefixResult = []docker.ContainerState{
				{ID: "aaaaaaaaaaaaaaaa", Name: current, Running: true},
				{ID: "bbbbbbbbbbbbbbbb", Name: tc.peerName, Running: true, Health: tc.peerHealth},
			}
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Replicas: 2}); err != nil {
				t.Fatal(err)
			}
			cookie := loginTestSession(t, rt, db)
			if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/rollout", `{"min_available":"1"}`); rec.Code != http.StatusOK {
				t.Fatalf("set policy = %d %s", rec.Code, rec.Body)
			}
			rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/containers/"+tc.ref+"/restart", "")
			if rec.Code != tc.want {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body, tc.want)
			}
		})
	}
}
