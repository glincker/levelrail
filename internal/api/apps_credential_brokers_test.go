package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeBrokerSecrets struct {
	SecretSetter
	have map[string]bool
}

func (f fakeBrokerSecrets) Exists(_ context.Context, _, key string) (bool, error) {
	return f.have[key], nil
}

func TestAppBrokerRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/credential-brokers"},
		{http.MethodPut, "/api/v1/apps/web/credential-brokers"},
		{http.MethodDelete, "/api/v1/apps/web/credential-brokers/x"},
	})
}

func TestAppBrokerSetListNeverReturnsSecretValue(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	rt.appBrokers = db
	rt.secrets = fakeBrokerSecrets{have: map[string]bool{"OPENAI_KEY": true}}

	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/credential-brokers", body))
		return rec
	}
	ok := `{"name":"openai","upstream":"https://api.openai.com/v1","header":"Authorization","value_prefix":"Bearer ","stored_key":"OPENAI_KEY","key_env":"OPENAI_API_KEY"}`
	if rec := put(ok); rec.Code != http.StatusOK {
		t.Fatalf("set status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/credential-brokers", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stored_key":"OPENAI_KEY"`) {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []string{
		`{"name":"x","upstream":"http://api.example.com","header":"Authorization","stored_key":"OPENAI_KEY"}`,
		`{"name":"x","upstream":"https://127.0.0.1","header":"Authorization","stored_key":"OPENAI_KEY"}`,
		`{"name":"x","upstream":"https://api.example.com","header":"Host","stored_key":"OPENAI_KEY"}`,
		`{"name":"x","upstream":"https://api.example.com","header":"Authorization","stored_key":"MISSING"}`,
	} {
		if rec := put(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d for %s, want 400", rec.Code, bad)
		}
	}
	del := httptest.NewRecorder()
	rt.Handler().ServeHTTP(del, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/credential-brokers/openai", ""))
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", del.Code)
	}
	rows, _ := db.ListAppBrokers(context.Background(), "web")
	if len(rows) != 0 {
		t.Errorf("rows after delete = %d", len(rows))
	}
	_ = store.ErrBrokerNotFound
}

func brokerTokenPut(rt *Router, plain, body string) int {
	req := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/credential-brokers", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestAppBrokerPutNeedsWriteSensitiveAndReadSensitiveToRepoint(t *testing.T) {
	rt, db := newTestRouter(t)
	seedWebAppForTest(t, db)
	rt.appBrokers = db
	rt.secrets = fakeBrokerSecrets{have: map[string]bool{"OPENAI_KEY": true}}
	body := func(up string) string {
		return `{"name":"openai","upstream":"` + up + `","header":"Authorization","stored_key":"OPENAI_KEY"}`
	}
	plain := newBranchTokenWith(t, db, "ro", []string{AbilityRead}, "")
	if code := brokerTokenPut(rt, plain, body("https://api.openai.com/v1")); code != http.StatusForbidden {
		t.Errorf("read only token = %d, want 403", code)
	}
	writer := newBranchTokenWith(t, db, "ws", []string{AbilityWriteSensitive})
	if code := brokerTokenPut(rt, writer, body("https://api.openai.com/v1")); code != http.StatusForbidden {
		t.Errorf("write:sensitive creating a route = %d, want 403", code)
	}
	root := newBranchTokenWith(t, db, "rt", []string{AbilityRoot})
	if code := brokerTokenPut(rt, root, body("https://api.openai.com/v1")); code != http.StatusOK {
		t.Fatalf("root create = %d", code)
	}
	if code := brokerTokenPut(rt, writer, body("https://evil.example.com/v1")); code != http.StatusForbidden {
		t.Errorf("repoint without read:sensitive = %d, want 403", code)
	}
	rows, _ := db.ListAppBrokers(context.Background(), "web")
	if len(rows) != 1 || rows[0].Upstream != "https://api.openai.com/v1" {
		t.Errorf("upstream changed: %+v", rows)
	}
	if code := brokerTokenPut(rt, writer, body("https://api.openai.com/v1")); code != http.StatusOK {
		t.Errorf("same upstream update = %d, want 200", code)
	}
}

func TestAppBrokerPutRefusesBadHeaderNames(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	rt.appBrokers = db
	rt.secrets = fakeBrokerSecrets{have: map[string]bool{"OPENAI_KEY": true}}
	for _, h := range []string{"", "X Key", "X-Key:", "X-Key\\nEvil"} {
		body := `{"name":"x","upstream":"https://api.example.com","header":"` + h + `","stored_key":"OPENAI_KEY"}`
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/credential-brokers", body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("header %q = %d, want 400", h, rec.Code)
		}
	}
}

// A rename that finishes while the route is being saved must not leave the
// route pointing at the old name.
func TestAppBrokerPutReadsAppUnderNameLock(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	rt.appBrokers = db
	have := map[string]bool{"OPENAI_KEY": true}
	rt.secrets = fakeBrokerSecrets{have: have}
	req := authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/credential-brokers",
		`{"name":"openai","upstream":"https://api.openai.com/v1","header":"Authorization","stored_key":"OPENAI_KEY"}`)

	unlock := lockAppName("web")
	defer unlock()
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		rt.Handler().ServeHTTP(rec, req)
		close(done)
	}()
	select {
	case <-done:
		t.Fatalf("route saved while the app lock was held: %d", rec.Code)
	case <-time.After(150 * time.Millisecond):
	}
	delete(have, "OPENAI_KEY")
	unlock()
	<-done
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for the renamed key", rec.Code)
	}
	if rows, _ := db.ListAppBrokers(context.Background(), "web"); len(rows) != 0 {
		t.Fatalf("routes = %+v, want none", rows)
	}
}
