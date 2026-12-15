package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSearchAllLogs_NodeAndHubSourcesNeedRoot(t *testing.T) {
	rt, db, _ := newTestRouterWithTelemetry(t)
	tok := seedMatrixToken(t, db, "reader-tok", []string{AbilityRead})
	for _, src := range []string{"hub", "node", "app,hub"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/logs/search?source="+src, nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("source=%s status = %d, want 403, body = %s", src, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/logs/search?source=app", nil)
	bearer(tok)(req)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("app source status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandleSearchAllLogs_RootSearchesHubActivity(t *testing.T) {
	rt, db, _ := newTestRouterWithTelemetry(t)
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/logs/search?source=hub&source=node", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
