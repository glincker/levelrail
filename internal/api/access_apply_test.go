package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccessChangesNudgeTheEdgeAtOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	nudger := &fakeNudge{}
	rt.reconcileNudger = nudger
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	const base = "/api/v1/apps/web/domains/app.example.com/waf"
	for i, req := range []struct{ method, body string }{
		{http.MethodPut, `{"rate_limit_rps":5}`},
		{http.MethodDelete, ""},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, req.method, base, req.body))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", req.method, rec.Code, rec.Body.String())
		}
		if nudger.count != i+1 {
			t.Fatalf("%s nudges = %d, want %d", req.method, nudger.count, i+1)
		}
	}
}
