package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSearchEngineAttachLinksAPIKey(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "find", Engine: store.EngineMeilisearch}); err != nil {
		t.Fatalf("seed database: %v", err)
	}

	do := func(method, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/apps/web/database", body))
		if rec.Code != want {
			t.Fatalf("%s status = %d, want %d, body = %s", method, rec.Code, want, rec.Body.String())
		}
	}
	linked := func() store.DatabaseEnvRef {
		t.Helper()
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatalf("get app: %v", err)
		}
		return svc.DatabaseEnv["MEILISEARCH_API_KEY"]
	}

	do(http.MethodPut, `{"database_name":"find"}`, http.StatusOK)
	if got := linked(); got.Database != "find" || got.Field != "password" {
		t.Fatalf("api key link = %+v, want find/password", got)
	}
	do(http.MethodDelete, "", http.StatusNoContent)
	if got := linked(); got.Database != "" {
		t.Fatalf("api key link after detach = %+v, want none", got)
	}
}
