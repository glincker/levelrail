package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeProtectApps struct {
	AppStore
	p *store.AppProtection
}

func (f *fakeProtectApps) GetAppProtection(context.Context, string) (*store.AppProtection, error) {
	return f.p, nil
}
func (f *fakeProtectApps) SetAppProtection(context.Context, string, string, string) error { return nil }
func (f *fakeProtectApps) ClearAppProtection(context.Context, string) (bool, error)       { return true, nil }

func TestAppLockRefusesWhenProtected(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{p: &store.AppProtection{Reason: "demo week"}}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/web", nil)
	if !rt.refuseIfProtected(w, r, "web") {
		t.Fatal("protected app was not refused")
	}
	if w.Code != http.StatusLocked || !strings.Contains(w.Body.String(), "demo week") {
		t.Fatalf("got %d %s, want 423 with the reason", w.Code, w.Body.String())
	}
}

func TestAppLockAllowsWhenNotProtected(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{}}
	w := httptest.NewRecorder()
	if rt.refuseIfProtected(w, httptest.NewRequest(http.MethodPut, "/x", nil), "web") {
		t.Fatalf("unprotected app refused: %d", w.Code)
	}
}

func TestAppLockPutRequiresReason(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/protection", strings.NewReader(`{"reason":"  "}`))
	r.SetPathValue("name", "web")
	rt.handlePutAppProtection(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", w.Code)
	}
}

func TestProtectBulkRestartSkipsProtected(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{p: &store.AppProtection{Reason: "demo week"}}}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/bulk?force=true", nil)
	reason, err := rt.restartGuard(r, store.DesiredService{Name: "web"}, disruptionRestart)
	if err != nil || !strings.Contains(reason, "demo week") {
		t.Fatalf("got %q %v, want skipped with reason", reason, err)
	}
}

func TestProtectEnvSettingsRefuses(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{p: &store.AppProtection{Reason: "demo week"}}}
	rt.envProtect.settings = failingEnvSettings{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/env/settings", strings.NewReader(`{}`))
	r.SetPathValue("name", "web")
	rt.handlePutEnvSettings(w, r)
	if w.Code != http.StatusLocked {
		t.Fatalf("got %d, want 423", w.Code)
	}
}

func TestProtectedAppRefusesSingleRestartAndStop(t *testing.T) {
	rt := &Router{apps: &fakeProtectApps{p: &store.AppProtection{Reason: "demo week"}}}
	for name, h := range map[string]http.HandlerFunc{"restart": rt.handleRestartApp, "stop": rt.handleStopApp} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/"+name, nil)
		r.SetPathValue("name", "web")
		h(w, r)
		if w.Code != http.StatusLocked {
			t.Fatalf("%s: got %d %s, want 423", name, w.Code, w.Body.String())
		}
	}
}
