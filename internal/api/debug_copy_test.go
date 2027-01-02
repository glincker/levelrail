package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

// debugCopyRuntime keeps created containers, so a copy goes through its whole life.
type debugCopyRuntime struct {
	*fakeTTYAppRuntime
	specs    map[string]docker.ContainerSpec
	live     map[string]*docker.ContainerState
	startErr error
	attached string
	onCreate func()
}

func (f *debugCopyRuntime) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	if hook := f.onCreate; hook != nil {
		f.onCreate = nil
		hook()
	}
	f.specs[s.Name] = s
	f.live[s.Name] = &docker.ContainerState{ID: s.Name, Name: s.Name, Image: s.Image, Labels: s.Labels, Created: time.Now()}
	return s.Name, nil
}

func (f *debugCopyRuntime) Start(_ context.Context, id string) error {
	f.live[id].Running = f.startErr == nil
	return f.startErr
}

func (f *debugCopyRuntime) Remove(_ context.Context, id string, _ bool) error {
	delete(f.live, id)
	return nil
}

func (f *debugCopyRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	return f.live[name], nil
}

func (f *debugCopyRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	var out []docker.ContainerState
	for name, s := range f.live {
		if strings.HasPrefix(name, prefix) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (f *debugCopyRuntime) ExecTTY(ctx context.Context, id string, o docker.ExecTTYOptions) (docker.ExecSession, error) {
	f.attached = id
	return f.fakeTTYAppRuntime.ExecTTY(ctx, id, o)
}

// leakySpecs returns everything a debug copy must not have, whatever the job builder does.
type leakySpecs struct{ scheduledtask.SpecBuilder }

func (leakySpecs) BuildJobSpec(_ context.Context, svc *store.DesiredService, _ docker.Runtime, name string, command []string, res *docker.Resources) (application.JobSpec, error) {
	return application.JobSpec{Spec: docker.ContainerSpec{
		Name: name, Image: svc.Image, Entrypoint: command[:1], Command: command[1:], Resources: res,
		Ports: []docker.PortBinding{{ContainerPort: 80}}, BindMounts: []docker.BindMount{{HostPath: "/"}},
		Volumes: []docker.VolumeMount{{Name: "data"}}, CapAdd: []string{"SYS_ADMIN"}, NoNewPrivilegesOff: true, NetworkMode: "host",
		Devices: []string{"/dev/kvm"}, GrantedDevices: []string{"/dev/kvm"}, HostNetworkGranted: true, Files: []docker.FileMount{{}},
	}}, nil
}

func newDebugCopyRouter(t *testing.T) (*Router, *store.DB, *debugCopyRuntime, *http.Cookie) {
	t.Helper()
	fake := &debugCopyRuntime{fakeTTYAppRuntime: newFakeTTYAppRuntime(), specs: map[string]docker.ContainerSpec{}, live: map[string]*docker.ContainerState{}}
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }),
		WithScheduledTaskRunner(&scheduledtask.Runner{NamePrefix: "lr", Specs: leakySpecs{}}))
	seedExecApp(t, db)
	return rt, db, fake, loginTestSession(t, rt, db)
}

func debugCopyCall(t *testing.T, rt *Router, c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, "/api/v1/apps/web/debug-copies"+path, body))
	return rec
}

func startTestDebugCopy(t *testing.T, rt *Router, c *http.Cookie) debugCopyResource {
	t.Helper()
	rec := debugCopyCall(t, rt, c, http.MethodPost, "", `{"ttl_seconds":999999}`)
	var got debugCopyResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusCreated || err != nil {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	return got
}

func TestDebugCopy_IsolatedAttachableAndSwept(t *testing.T) {
	rt, db, fake, cookie := newDebugCopyRouter(t)
	got := startTestDebugCopy(t, rt, cookie)
	name := "lr-debug-web-" + got.ID
	s := fake.specs[name]
	if len(s.Ports)+len(s.Volumes)+len(s.BindMounts)+len(s.CapAdd)+len(s.Devices)+len(s.GrantedDevices)+len(s.Files) != 0 || s.HostNetworkGranted || s.NoNewPrivilegesOff || s.NetworkMode != "" {
		t.Errorf("copy got ports, storage or privileges: %+v", s)
	}
	if s.Resources == nil || s.Resources.MemoryBytes != 512<<20 {
		t.Errorf("memory limit = %+v, want the setting default", s.Resources)
	}
	if left := time.Until(got.ExpiresAt); left > 4*time.Hour {
		t.Errorf("lifetime %s is past the maximum", left)
	}

	conn := dialTestTerminal(t, rt, cookie, "?debug_copy="+got.ID)
	<-fake.started
	_ = conn.Close(websocket.StatusNormalClosure, "")
	if fake.attached != name {
		t.Errorf("terminal attached to %q, want %q", fake.attached, name)
	}

	if left, err := rt.SweepDebugCopies(context.Background(), time.Now()); err != nil || left != 1 {
		t.Fatalf("early sweep left %d, err %v", left, err)
	}
	if err := db.SetServiceExecEnabled(context.Background(), "web", false); err != nil {
		t.Fatal(err)
	}
	if rec := debugCopyCall(t, rt, cookie, http.MethodPost, "", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("create with exec off = %d, want 403", rec.Code)
	}
	if left, err := rt.SweepDebugCopies(context.Background(), time.Now()); err != nil || left != 0 || len(fake.live) != 0 {
		t.Errorf("sweep after exec was switched off left %d (%d live), err %v", left, len(fake.live), err)
	}
}

func TestDebugCopy_ExpiresAndIsCapped(t *testing.T) {
	rt, _, fake, cookie := newDebugCopyRouter(t)
	got := startTestDebugCopy(t, rt, cookie)
	startTestDebugCopy(t, rt, cookie)
	if rec := debugCopyCall(t, rt, cookie, http.MethodPost, "", `{}`); rec.Code != http.StatusTooManyRequests {
		t.Errorf("third copy = %d, want 429", rec.Code)
	}
	if rec := debugCopyCall(t, rt, cookie, http.MethodDelete, "/"+got.ID, ""); rec.Code != http.StatusNoContent || len(fake.live) != 1 {
		t.Errorf("delete = %d with %d left", rec.Code, len(fake.live))
	}
	if _, err := rt.SweepDebugCopies(context.Background(), time.Now().Add(5*time.Hour)); err != nil || len(fake.live) != 0 {
		t.Errorf("expired copy survived, err %v", err)
	}
}

func TestDebugCopy_Refusals(t *testing.T) {
	rt, db, fake, cookie := newDebugCopyRouter(t)
	ctx := context.Background()

	other := store.DeployAttempt{ID: "dep_other", ServiceName: "other", Image: "x:1", Status: store.DeployAttemptStatusFailed, StartedAt: time.Now()}
	waiting := store.DeployAttempt{ID: "dep_wait", ServiceName: "web", Image: "x:2", Status: store.DeployAttemptStatusAwaitingApproval, StartedAt: time.Now()}
	rejected := store.DeployAttempt{ID: "dep_rej", ServiceName: "web", Image: "x:3", Status: store.DeployAttemptStatusFailed, StartedAt: time.Now()}
	gated := store.DeployAttempt{ID: "dep_gate", ServiceName: "web", Image: "x:4", Status: store.DeployAttemptStatusFailed, StartedAt: time.Now()}
	sameTag := store.DeployAttempt{ID: "dep_same", ServiceName: "web", Image: "x:4", Status: store.DeployAttemptStatusFailed, StartedAt: time.Now()}
	for _, a := range []store.DeployAttempt{other, waiting, rejected, gated, sameTag} {
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDeployAttemptGateBlocked(ctx, "dep_gate", true); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployApproval(ctx, store.DeployApproval{ID: "ap1", ServiceName: "web", Image: "x:3", Action: store.DeployApprovalActionReplay,
		HeldAttemptID: "dep_rej", Status: store.DeployApprovalStatusRejected, RequestedByType: "user", RequestedBy: "u"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"dep_other": http.StatusNotFound, "dep_wait": http.StatusConflict, "dep_rej": http.StatusForbidden,
		"dep_gate": http.StatusForbidden, "dep_same": http.StatusForbidden} {
		if rec := debugCopyCall(t, rt, cookie, http.MethodPost, "", `{"deploy_id":"`+id+`"}`); rec.Code != want {
			t.Errorf("deploy %s = %d %s, want %d", id, rec.Code, rec.Body, want)
		}
	}

	fake.startErr = errors.New(`exec: "/bin/sh": stat /bin/sh: no such file or directory`)
	if rec := debugCopyCall(t, rt, cookie, http.MethodPost, "", `{}`); rec.Code != http.StatusUnprocessableEntity || len(fake.live) != 0 {
		t.Errorf("image without a shell = %d with %d containers left", rec.Code, len(fake.live))
	}
}

func TestDebugCopy_ConcurrentCreatesKeepTheCap(t *testing.T) {
	rt, _, fake, cookie := newDebugCopyRouter(t)
	startTestDebugCopy(t, rt, cookie)
	second := 0
	fake.onCreate = func() { second = debugCopyCall(t, rt, cookie, http.MethodPost, "", `{}`).Code }
	startTestDebugCopy(t, rt, cookie)
	if second != http.StatusConflict || len(fake.live) != 2 {
		t.Errorf("create during another create = %d with %d copies, want 409 and the cap of 2", second, len(fake.live))
	}
}

func TestDebugCopy_EndsWhenTheAppCouldNoLongerGetOne(t *testing.T) {
	for name, change := range map[string]func(context.Context, *store.DB) error{
		"egress allowlist": func(ctx context.Context, db *store.DB) error {
			return db.UpdateServiceEgressPolicy(ctx, "web", &store.ServiceEgressPolicy{Mode: store.EgressModeAllowlist})
		},
		"other server": func(ctx context.Context, db *store.DB) error { return db.UpdateServiceNode(ctx, "web", "node-2") },
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, fake, cookie := newDebugCopyRouter(t)
			got := startTestDebugCopy(t, rt, cookie)
			ctx := context.Background()
			if err := change(ctx, db); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/terminal?debug_copy="+got.ID, ""))
			if rec.Code != http.StatusConflict {
				t.Errorf("terminal before the cleanup = %d, want 409", rec.Code)
			}
			if left, err := rt.SweepDebugCopies(ctx, time.Now()); err != nil || left != 0 || len(fake.live) != 0 {
				t.Errorf("sweep left %d (%d live), err %v", left, len(fake.live), err)
			}
		})
	}
}

func TestDebugOriginalCommandDropsEmptyEntrypoint(t *testing.T) {
	svc := &store.DesiredService{Entrypoint: []string{""}, Command: []string{"serve", "--now"}}
	got := debugOriginalCommand(context.Background(), newFakeTTYAppRuntime(), svc, "x:1")
	if !slices.Equal(got, []string{"serve", "--now"}) {
		t.Fatalf("command = %q", got)
	}
}
