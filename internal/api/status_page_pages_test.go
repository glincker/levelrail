package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func createSubPage(t *testing.T, rt *Router, cookie *http.Cookie, body string) statusSubPageResource {
	t.Helper()
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/pages", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create page: %d %s", rec.Code, rec.Body)
	}
	var out statusSubPageResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func getAs(rt *Router, target, password string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if password != "" {
		req.SetBasicAuth("x", password)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestStatusSubPage_PasswordDoesNotCrossPages(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	createSubPage(t, rt, cookie, `{"slug":"a","enabled":true,"password":"password-for-a"}`)
	createSubPage(t, rt, cookie, `{"slug":"b","enabled":true,"password":"password-for-b"}`)

	if code := getAs(rt, "/public/status/p/a", "password-for-a").Code; code != http.StatusOK {
		t.Fatalf("own password: %d", code)
	}
	for _, target := range []string{"/public/status/p/b", "/public/status/p/b/status.json", "/public/status/p/b/badge.svg"} {
		if code := getAs(rt, target, "password-for-a").Code; code != http.StatusUnauthorized {
			t.Errorf("%s with the other page's password: %d", target, code)
		}
	}
}

func TestStatusSubPage_HiddenPagesLookTheSame(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	if p := createSubPage(t, rt, cookie, `{"slug":"off","password":"password-for-off"}`); p.Enabled {
		t.Fatal("a new page must be off")
	}
	unknown := getAs(rt, "/public/status/p/nope", "")
	for _, target := range []string{"/public/status/p/off", "/public/status/p/NOPE", "/public/status/p/-bad"} {
		rec := getAs(rt, target, "")
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() || rec.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s: %d %q", target, rec.Code, rec.Body)
		}
	}
}

func TestStatusSubPage_IncidentsStayOnTheirPage(t *testing.T) {
	rt, db, cookie := newStatusRouter(t, 1000)
	ctx := context.Background()
	rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page", `{"enabled":true,"title":"Main"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable default: %d %s", rec.Code, rec.Body)
	}
	a := createSubPage(t, rt, cookie, `{"slug":"a","enabled":true}`)
	b := createSubPage(t, rt, cookie, `{"slug":"b","enabled":true}`)
	if err := db.SaveStatusComponent(ctx, store.StatusComponent{ID: "sc_a", Kind: "app", Target: "web", DisplayName: "Customer A"}); err != nil {
		t.Fatal(err)
	}
	rec = apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page/pages/"+a.ID+"/components", `{"component_ids":["sc_a"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body)
	}
	rec = apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/incidents",
		`{"title":"Outage for A","kind":"incident","status":"investigating","body":"looking","component_ids":["sc_a"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("incident: %d %s", rec.Code, rec.Body)
	}
	var inc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &inc); err != nil {
		t.Fatal(err)
	}

	if code := getAs(rt, "/public/status/p/a/incidents/"+inc.ID, "").Code; code != http.StatusOK {
		t.Fatalf("own page: %d", code)
	}
	for _, target := range []string{"/public/status/p/b/incidents/" + inc.ID, "/public/status/incidents/" + inc.ID, "/public/status/p/b/badge.svg?component=sc_a", "/public/status/badge.svg?component=sc_a"} {
		if code := getAs(rt, target, "").Code; code != http.StatusNotFound {
			t.Errorf("%s: %d", target, code)
		}
	}
	for _, target := range []string{"/public/status.json", "/public/status.rss", "/public/status/p/b/status.json"} {
		body := getAs(rt, target, "").Body.String()
		if strings.Contains(body, "Outage for A") || strings.Contains(body, "Customer A") {
			t.Errorf("%s leaks page a: %s", target, body)
		}
	}
	if rt.onDefaultStatusPage(ctx, []string{"sc_a"}) || !rt.onDefaultStatusPage(ctx, nil) {
		t.Error("default page fan-out scope is wrong")
	}

	if code := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/status-page/pages/"+a.ID, "").Code; code != http.StatusConflict {
		t.Errorf("delete with components: %d", code)
	}
	rec = apiDo(t, rt, cookie, http.MethodPut, "/api/v1/status-page/pages/"+b.ID+"/components", `{"component_ids":["sc_a"]}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("take another page's component: %d", rec.Code)
	}
}

func TestStatusSubPage_CapAndSlug(t *testing.T) {
	t.Setenv("APP_STATUS_PAGES_MAX", "1")
	rt, _, cookie := newStatusRouter(t, 1000)
	if code := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/pages", `{"slug":"Not Valid"}`).Code; code != http.StatusBadRequest {
		t.Fatalf("bad slug: %d", code)
	}
	createSubPage(t, rt, cookie, `{"slug":"a"}`)
	if code := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/pages", `{"slug":"b"}`).Code; code != http.StatusBadRequest {
		t.Fatalf("over the cap: %d", code)
	}
}

func TestStatusSubPage_MixedIncidentWebhookOmitsPrivateNames(t *testing.T) {
	webhookEnv(t)
	rt, db, cookie := newStatusRouter(t, 1000)
	enableStatusPage(t, rt, cookie)
	recv := newStatusHookReceiver(t, http.StatusOK)
	createStatusHook(t, rt, cookie, recv.srv.URL, `["incident_opened"]`)
	a := createSubPage(t, rt, cookie, `{"slug":"a","enabled":true}`)
	ctx := context.Background()
	for _, c := range []store.StatusComponent{
		{ID: "sc_pub", Kind: "app", Target: "web", DisplayName: "Public API"},
		{ID: "sc_priv", Kind: "app", Target: "db", DisplayName: "Secret Customer"},
	} {
		if err := db.SaveStatusComponent(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetStatusPageComponents(ctx, a.ID, []string{"sc_priv"}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/status-page/incidents",
		`{"title":"Mixed outage","kind":"incident","status":"investigating","body":"looking","component_ids":["sc_pub","sc_priv"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("incident: %d %s", rec.Code, rec.Body)
	}
	drainStatusHooks(t, rt, 1)

	calls := recv.snapshot()
	if len(calls) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(calls))
	}
	if body := string(calls[0].body); !strings.Contains(body, "Public API") || strings.Contains(body, "Secret Customer") {
		t.Errorf("payload names the wrong components: %s", body)
	}
}

func TestStatusSubPage_DeleteWaitsForSave(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	p := createSubPage(t, rt, cookie, `{"slug":"a"}`)

	rt.statusHost.saveMu.Lock()
	done := make(chan int, 1)
	go func() {
		done <- apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/status-page/pages/"+p.ID, "").Code
	}()
	select {
	case code := <-done:
		rt.statusHost.saveMu.Unlock()
		t.Fatalf("delete did not wait for the save lock: %d", code)
	case <-time.After(200 * time.Millisecond):
	}
	rt.statusHost.saveMu.Unlock()
	if code := <-done; code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
}

// A request that fails validation answers while the lock is held, so no DNS lookup runs under it.
func TestStatusPage_BrandingCheckedBeforeSaveLock(t *testing.T) {
	rt, _, cookie := newStatusRouter(t, 1000)
	rt.statusHost.saveMu.Lock()
	defer rt.statusHost.saveMu.Unlock()
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/api/v1/status-page"},
		{http.MethodPost, "/api/v1/status-page/pages"},
	} {
		done := make(chan int, 1)
		go func() {
			done <- apiDo(t, rt, cookie, c.method, c.path, `{"slug":"a","logo_url":"https://127.0.0.1/x.png","accent":"red"}`).Code
		}()
		select {
		case code := <-done:
			if code != http.StatusBadRequest {
				t.Errorf("%s: %d", c.path, code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: validation waited for the save lock", c.path)
		}
	}
}
