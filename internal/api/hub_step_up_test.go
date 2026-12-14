package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHubStepUpGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active","plan":{"name":"Free"}}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/settings":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"},{"id":"always_use_https","value":"off"}]}`)
		default:
			_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/cloudflare/zones/example.com/settings"

	if rec := doPolicy(t, rt, cookie, http.MethodPatch, path+"?dry_run=true", `{"ssl":"strict"}`); rec.Code != http.StatusOK {
		t.Fatalf("dry run needs no step-up: %d %s", rec.Code, rec.Body)
	}

	rec := doPolicy(t, rt, cookie, http.MethodPatch, path, `{"ssl":"strict"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"error":"step_up_required"`) ||
		!strings.Contains(rec.Body.String(), `"action":"hub_critical"`) || !strings.Contains(rec.Body.String(), `"provider":"cloudflare"`) {
		t.Fatalf("critical apply without grant: %d %s", rec.Code, rec.Body)
	}

	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	if rec := doPolicy(t, rt, cookie, http.MethodPatch, path, `{"ssl":"strict"}`); rec.Code != http.StatusOK {
		t.Fatalf("critical apply with grant: %d %s", rec.Code, rec.Body)
	}
}

func TestHubStepUpNonCriticalAndBulk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"z1","name":"example.com","status":"active","plan":{"name":"Free"}}],"result_info":{"page":1,"total_pages":1}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/settings":
			_, _ = fmt.Fprint(w, `{"success":true,"result":[{"id":"ssl","value":"full"},{"id":"always_use_https","value":"off"}]}`)
		default:
			_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	cookie := loginTestSession(t, rt, db)
	rec := doPolicy(t, rt, cookie, http.MethodPatch, "/api/v1/cloudflare/zones/example.com/settings", `{"always_use_https":"on"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("non-critical apply: %d %s", rec.Code, rec.Body)
	}
	if rt.hubBulkNeedsStepUp(t.Context(), 24) || !rt.hubBulkNeedsStepUp(t.Context(), 25) {
		t.Fatal("bulk threshold should default to 25")
	}
}
