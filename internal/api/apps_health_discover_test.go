package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/probe"
)

// containerPort extracts the real loopback port an httptest.Server bound,
// so a fake docker.Runtime's InspectByName can report it as the probed
// container's own published port: the same loopback-HTTP-round-trip
// approach internal/probe's own tests use, rather than mocking the
// transport.
func containerPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse test server port: %v", err)
	}
	return port
}

func TestHandleDiscoverAppHealth_FindsTheRealWorkingPath(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{
		ID: "c1", Name: "web", Running: true,
		Ports: []docker.PortBinding{{ContainerPort: 22, HostPort: 2222}, {ContainerPort: 3000, HostPort: containerPort(t, srv)}},
	}}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}

	var resp healthDiscoveryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Found != "/healthz" {
		t.Errorf("Found = %q, want /healthz", resp.Found)
	}
	if len(resp.Attempts) != len(discoverHealthCandidatePaths) {
		t.Errorf("len(Attempts) = %d, want every candidate path tried (%d)", len(resp.Attempts), len(discoverHealthCandidatePaths))
	}
	var sawHealthz bool
	for _, a := range resp.Attempts {
		if a.Path != "/healthz" {
			if a.Success {
				t.Errorf("path %q reported success, want only /healthz to succeed against this fixture", a.Path)
			}
			continue
		}
		sawHealthz = true
		if !a.Success {
			t.Errorf("/healthz attempt = %+v, want Success true", a)
		}
	}
	if !sawHealthz {
		t.Fatal("/healthz was never attempted")
	}
}

func TestHandleDiscoverAppHealth_NoMatch(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{
		ID: "c1", Name: "web", Running: true,
		Ports: []docker.PortBinding{{ContainerPort: 22, HostPort: 2222}, {ContainerPort: 3000, HostPort: containerPort(t, srv)}},
	}}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", rec.Code, rec.Body.String())
	}

	var resp healthDiscoveryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Found != "" {
		t.Errorf("Found = %q, want empty: nothing matched", resp.Found)
	}
	for _, a := range resp.Attempts {
		if a.Success {
			t.Errorf("path %q reported success against a fixture that always 503s", a.Path)
		}
		if a.Error == "" {
			t.Errorf("path %q has no Error text despite failing", a.Path)
		}
	}
}

func TestHandleDiscoverAppHealth_NoPort(t *testing.T) {
	t.Parallel()
	fake := &fakeExecAppRuntime{}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "levelrail/web:1"}); err != nil {
		t.Fatalf("seed app: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	if fake.inspectByNameCalls != nil {
		t.Error("InspectByName should never be reached when the app has no port")
	}
}

func TestHandleDiscoverAppHealth_NoRunningContainer(t *testing.T) {
	t.Parallel()
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Name: "web", Running: false}}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no running container") {
		t.Errorf("body = %s, want a message naming the missing running container", rec.Body.String())
	}
}

func TestHandleDiscoverAppHealth_NotConfigured(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t) // no WithExecRuntime
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501, body = %s", rec.Code, rec.Body.String())
	}
}

type hostProbeExecRuntime struct {
	*fakeExecAppRuntime
	can bool
	err error
}

func (h hostProbeExecRuntime) ProbesOnHost() bool { return h.can }
func (h hostProbeExecRuntime) CheckRemote(_ context.Context, _ string, cfg probe.Config) error {
	if h.err == nil && cfg.Path != "/ping" {
		return errors.New("status 404")
	}
	return h.err
}

// Another process answers every path on this host's loopback at the port the
// remote container publishes, so any local fallback shows up as a success.
func TestHandleDiscoverAppHealth_RemoteNodeNeverProbesLocalLoopback(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		can        bool
		remoteErr  error
		mesh       meshpath.Resolver
		wantStatus int
		wantFound  string
	}{
		{name: "agent cannot probe", wantStatus: http.StatusConflict},
		{name: "agent cannot probe, node not on the mesh", mesh: stubPath{NoMesh: true}, wantStatus: http.StatusConflict},
		{name: "mesh down", mesh: stubPath{Reason: "handshake is stale"}, can: true, wantStatus: http.StatusConflict},
		{name: "agent probes its own host", can: true, wantStatus: http.StatusOK, wantFound: "/ping"},
		{name: "agent loses the ability mid run", can: true, remoteErr: probe.ErrRemoteUnsupported, wantStatus: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
			defer srv.Close()
			fake := hostProbeExecRuntime{can: tt.can, err: tt.remoteErr, fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{
				ID: "c1", Name: "web", Running: true,
				Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: containerPort(t, srv), HostIP: "127.0.0.1"}},
			}}}
			db := openTestDB(t)
			rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
			if tt.mesh != nil {
				rt.SetMeshPaths(tt.mesh)
			}
			cookie := loginTestSession(t, rt, db)
			seedExecApp(t, db)
			if err := db.UpdateServiceNode(context.Background(), "web", "node_remote"); err != nil {
				t.Fatal(err)
			}

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/health/discover", ""))
			var resp healthDiscoveryResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			if rec.Code != tt.wantStatus || resp.Found != tt.wantFound {
				t.Errorf("status = %d found = %q, want %d %q, body = %s", rec.Code, resp.Found, tt.wantStatus, tt.wantFound, rec.Body.String())
			}
			if n := hits.Load(); n != 0 {
				t.Errorf("this host's loopback was probed %d times", n)
			}
		})
	}
}

type stubPath meshpath.Path

func (p stubPath) Path(context.Context, string) (meshpath.Path, error) { return meshpath.Path(p), nil }
