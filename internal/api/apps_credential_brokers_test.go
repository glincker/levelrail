package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
