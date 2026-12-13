package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestAppStatusPage_DisabledNeverPublicEnabledExposesOnlyAllowed(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 100)
	seedApp(t, db, "secret-internal-app")
	seedApp(t, db, "hidden-app")
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"title":"Acme"}`); rec.Code != http.StatusOK {
		t.Fatalf("enable page = %d", rec.Code)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/secret-internal-app/status-page", `{"enabled":true,"title":"Payments"}`); rec.Code != http.StatusOK {
		t.Fatalf("enable app = %d, %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/ghost/status-page", `{"enabled":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown app = %d, want 404", rec.Code)
	}
	for _, path := range []string{"/public/status", "/public/status.json"} {
		body := publicGet(rt, path).Body.String()
		if !strings.Contains(body, "Payments") {
			t.Errorf("%s must show the enabled app display name", path)
		}
		for _, leak := range []string{"secret-internal-app", "hidden-app", "img:v1"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s leaks %q", path, leak)
			}
		}
	}
	if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/secret-internal-app/status-page", `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatalf("disable app = %d", rec.Code)
	}
	if body := publicGet(rt, "/public/status.json").Body.String(); strings.Contains(body, "Payments") {
		t.Error("a disabled app must not appear publicly")
	}
}
