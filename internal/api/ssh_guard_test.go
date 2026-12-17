package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sshguard"
)

func TestSSHGuardAPIAuthz(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	var ops []string
	rt.sshGuard.local = func(_ context.Context, req sshguard.Request) (sshguard.Response, error) {
		ops = append(ops, req.Op)
		return sshguard.Response{Supported: true}, nil
	}
	read := mintTokenBody(t, rt, cookie, `{"name":"ro","abilities":["read"]}`)
	call := func(method, path, body, token string) int {
		req := httptest.NewRequest(method, "/api/v1/nodes/"+NodeGuardrailLocalID+"/ssh-guard"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, req)
		return w.Code
	}
	if got := call(http.MethodGet, "", "", read.Token); got != http.StatusOK {
		t.Fatalf("read status = %d", got)
	}
	for _, c := range [][3]string{{http.MethodPut, "", `{"enabled":true}`}, {http.MethodPost, "/unblock", `{"ip":"198.51.100.1"}`},
		{http.MethodPost, "/allow", `{"cidr":"198.51.100.0/24"}`}, {http.MethodDelete, "/allow", `{"cidr":"198.51.100.0/24"}`}} {
		if got := call(c[0], c[1], c[2], read.Token); got != http.StatusForbidden {
			t.Errorf("read token %s %s = %d, want 403", c[0], c[1], got)
		}
		if got := call(c[0], c[1], c[2], ""); got != http.StatusOK {
			t.Errorf("admin %s %s = %d, want 200", c[0], c[1], got)
		}
	}
	if got := call(http.MethodPost, "/unblock", `{"all":true}`, ""); got != http.StatusOK || !strings.Contains(strings.Join(ops, ","), sshguard.OpFlush) {
		t.Fatalf("unblock all = %d, ops %v", got, ops)
	}
	if _, err := rt.runtimeSettings.Set(t.Context(), runtimesettings.KeySSHGuardAllow, []byte(`[]`), "test"); err == nil {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/runtime/"+runtimesettings.KeySSHGuardNodes, strings.NewReader(`{"value":[]}`))
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("general settings write = %d, want 400", w.Code)
		}
	} else if !errors.Is(err, errSSHGuardManaged) {
		t.Errorf("direct set: %v", err)
	}
	if got := call(http.MethodPut, "", `{"enabled":false}`, ""); got != http.StatusOK || !strings.Contains(strings.Join(ops, ","), sshguard.OpOff) {
		t.Fatalf("off = %d, ops %v", got, ops)
	}
}
