package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleGetAppNetwork_UnknownApp_NotFound(t *testing.T) {
	fake := &fakeExecAppRuntime{}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/nonexistent/network", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

// TestHandleGetAppNetwork_NoRuntimeConfigured proves a control plane
// with no NodeRuntimeResolver still answers with the declared container
// port, degrading rather than failing, the same "absence is a reportable
// empty state" shape handleListImages already follows.
func TestHandleGetAppNetwork_NoRuntimeConfigured(t *testing.T) {
	rt, db := newTestRouter(t) // no WithExecRuntime
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ContainerPort != 3000 {
		t.Errorf("ContainerPort = %d, want 3000", got.ContainerPort)
	}
	if got.Running || got.HostPort != 0 {
		t.Errorf("got %+v, want Running=false HostPort=0", got)
	}
}

func TestHandleGetAppNetwork_RunningWithHostPort(t *testing.T) {
	fake := &fakeExecAppRuntime{
		inspectState: &docker.ContainerState{
			ID:      "c1",
			Running: true,
			Ports:   []docker.PortBinding{{ContainerPort: 3000, HostPort: 52308, Protocol: "tcp"}},
		},
	}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ContainerPort != 3000 {
		t.Errorf("ContainerPort = %d, want 3000", got.ContainerPort)
	}
	if !got.Running {
		t.Error("Running = false, want true")
	}
	if got.HostPort != 52308 {
		t.Errorf("HostPort = %d, want 52308", got.HostPort)
	}
}

func TestHandleGetAppNetwork_StoppedOrMissing_NoHostPort(t *testing.T) {
	tests := []struct {
		name  string
		state *docker.ContainerState
	}{
		{name: "never deployed", state: nil},
		{name: "exists but stopped", state: &docker.ContainerState{ID: "c1", Running: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeExecAppRuntime{inspectState: tc.state}
			rt, db := newTestRouterWithExecRuntime(t, fake)
			cookie := loginTestSession(t, rt, db)
			seedExecApp(t, db)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
			}

			var got networkResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Running || got.HostPort != 0 {
				t.Errorf("got %+v, want Running=false HostPort=0", got)
			}
		})
	}
}

// TestHandleGetAppNetwork_NodeResolverError proves an unreachable node
// degrades to a plain 200 with no host port rather than a 502: unlike
// exec (a genuine action that cannot proceed without a live node), this
// is a passive status read that should still report the declared port
// even when the live lookup can't be completed.
func TestHandleGetAppNetwork_NodeResolverError(t *testing.T) {
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) {
		return nil, errors.New("node not registered")
	}
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ContainerPort != 3000 {
		t.Errorf("ContainerPort = %d, want 3000", got.ContainerPort)
	}
	if got.Running {
		t.Error("Running = true, want false")
	}
}

// TestHandleGetAppNetwork_InspectBoundedByTimeout proves the live
// InspectByName call is never handed the bare request context (which
// carries no deadline of its own): an unresponsive Docker daemon must
// time this request out rather than hang the Network tab's page load
// forever.
func TestHandleGetAppNetwork_InspectBoundedByTimeout(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	if fake.gotInspectCtx == nil {
		t.Fatal("InspectByName was never called")
	}
	if _, ok := fake.gotInspectCtx.Deadline(); !ok {
		t.Error("InspectByName's context has no deadline, want one bounded by dockerInspectTimeout")
	}
}

// TestHandleGetAppNetwork_NoDomains_PublicHostSet_FallbackURL proves the
// same zero-config sslip.io URL internal/reconcile/ingress's Reconcile
// pass routes an app under is also surfaced here, so the dashboard/CLI
// can show an operator a copyable link without them ever configuring a
// domain.
func TestHandleGetAppNetwork_NoDomains_PublicHostSet_FallbackURL(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return fake, nil }
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver), WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db) // "web", no Domains

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := "https://web.203-0-113-5.sslip.io"; got.FallbackURL != want {
		t.Errorf("FallbackURL = %q, want %q", got.FallbackURL, want)
	}
}

// TestHandleGetAppNetwork_HasDomain_NoFallbackURL proves an app with a
// real, operator-configured domain never gets a fallback URL alongside
// it: the domain the operator actually set is the one true address,
// there's no reason to also compute and show a second, synthetic one.
func TestHandleGetAppNetwork_HasDomain_NoFallbackURL(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return fake, nil }
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver), WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	svc := store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Domains: []string{"web.example.com"}}
	if err := db.SaveDesiredService(context.Background(), svc); err != nil {
		t.Fatalf("seed app: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.FallbackURL != "" {
		t.Errorf("FallbackURL = %q, want empty when a real domain is configured", got.FallbackURL)
	}
}

// TestHandleGetAppNetwork_NoDomains_NoPublicHost_NoFallbackURL proves
// the default (no APP_PUBLIC_HOST configured) never surfaces a
// fallback URL, matching the reconciler's own "no route" default.
func TestHandleGetAppNetwork_NoDomains_NoPublicHost_NoFallbackURL(t *testing.T) {
	fake := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}
	rt, db := newTestRouterWithExecRuntime(t, fake) // no WithPublicHost
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got networkResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.FallbackURL != "" {
		t.Errorf("FallbackURL = %q, want empty with no APP_PUBLIC_HOST configured", got.FallbackURL)
	}
}

func TestNetworkAppRoute_RequiresAuth(t *testing.T) {
	rt, _ := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/network", nil)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestHandleGetApp_FallbackURL(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web", ""))
	var got struct {
		FallbackURL string `json:"fallback_url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := "https://web.203-0-113-5.sslip.io"; got.FallbackURL != want {
		t.Errorf("fallback_url = %q, want %q", got.FallbackURL, want)
	}

	if err := db.UpdateIngressSettings(t.Context(), store.IngressSettings{FallbackDomainsDisabled: true}); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web", ""))
	got.FallbackURL = ""
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.FallbackURL != "" {
		t.Errorf("fallback_url = %q with the toggle off, want empty", got.FallbackURL)
	}
}

func TestHandleListDomains_AutomaticHostnames(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	list := func() []domainResource {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/domains", ""))
		var out []domainResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}
	got := list()
	if len(got) != 1 || got[0].Domain != "web.203-0-113-5.sslip.io" || !got[0].Automatic || got[0].ServiceName != "web" {
		t.Fatalf("domains = %+v, want one automatic web hostname", got)
	}
	if err := db.UpdateIngressSettings(t.Context(), store.IngressSettings{FallbackDomainsDisabled: true}); err != nil {
		t.Fatal(err)
	}
	if got = list(); len(got) != 0 {
		t.Fatalf("domains = %+v with the toggle off, want none", got)
	}
}

// Retained deploy copies are managed by the platform, so neither the domains list
// nor the fleet audit (the source of "health discover --all") may show them.
func TestRetainedCopyHiddenFromDomainsAndFleetAudit(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost("203.0.113.5"))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)
	copySvc := store.DesiredService{Name: "web-depkaa9", Image: "web:old", Port: 80}
	if err := db.SaveSuspendedDesiredService(t.Context(), copySvc); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployURL(t.Context(), store.DeployURL{ServiceName: copySvc.Name, AppName: "web", AttemptID: "dep_kaa9"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/domains", "/api/v1/fleet-audit"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, `"web"`) || strings.Contains(body, copySvc.Name) {
			t.Errorf("%s = %d %s, want web without its retained copy", path, rec.Code, body)
		}
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/"+copySvc.Name, ""))
	if rec.Code != http.StatusConflict {
		t.Errorf("delete copy = %d %s, want 409 saying the platform manages it", rec.Code, rec.Body.String())
	}
}

func TestHandleGetAppNetwork_RolloutKeepsServingHostPort(t *testing.T) {
	tests := []struct {
		name        string
		list        []docker.ContainerState
		wantHost    int
		wantRunning bool
		wantRollout bool
	}{
		{"old release serving", []docker.ContainerState{
			{Name: "web-aaaaaaaa", Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 41000}}},
		}, 41000, true, true},
		{"only a sidecar and extra replica", []docker.ContainerState{
			{Name: "web-aaaaaaaa-egress", Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 41001}}},
			{Name: "web-aaaaaaaa-r1", Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 41002}}},
		}, 0, false, false},
		{"old release stopped", []docker.ContainerState{
			{Name: "web-aaaaaaaa", Running: false, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 41000}}},
		}, 0, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeExecAppRuntime{listByPrefixResult: tt.list}
			rt, db := newTestRouterWithExecRuntime(t, fake)
			cookie := loginTestSession(t, rt, db)
			seedExecApp(t, db)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
			var got networkResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.HostPort != tt.wantHost || got.Running != tt.wantRunning || got.RolloutInProgress != tt.wantRollout {
				t.Fatalf("got %+v, want host=%d running=%v rollout=%v", got, tt.wantHost, tt.wantRunning, tt.wantRollout)
			}
		})
	}
}

func TestHandleGetAppNetwork_FailingCandidateIsNotAdvertised(t *testing.T) {
	fake := &fakeExecAppRuntime{
		inspectState: &docker.ContainerState{Name: "web-bbbbbbbb", Running: true,
			Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 42000}}},
		listByPrefixResult: []docker.ContainerState{
			{Name: "web-aaaaaaaa", Running: true, Ports: []docker.PortBinding{{ContainerPort: 3000, HostPort: 41000}}},
		},
	}
	rt, db := newTestRouterWithExecRuntime(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)

	get := func() networkResource {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/network", ""))
		var got networkResource
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return got
	}
	if got := get(); got.HostPort != 42000 {
		t.Fatalf("no failing condition: host port = %d, want the target's 42000", got.HostPort)
	}
	conds := []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: "ReadinessFailed"}}
	if err := db.UpsertConditions(t.Context(), applicationControllerName("web"), conds); err != nil {
		t.Fatal(err)
	}
	if got := get(); got.HostPort != 41000 || !got.RolloutInProgress {
		t.Fatalf("failing candidate: got %+v, want the serving replica's 41000", got)
	}
}
