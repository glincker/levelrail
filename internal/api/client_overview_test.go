package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientOverviewServesAndReusesUntilAChange(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	get := func(etag string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodGet, "/api/v1/overview", "")
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	first := get("")
	if first.Code != http.StatusOK || first.Header().Get("ETag") == "" {
		t.Fatalf("overview = %d %s", first.Code, first.Body.String())
	}
	etag := first.Header().Get("ETag")
	if rec := get(etag); rec.Code != http.StatusNotModified {
		t.Fatalf("unchanged = %d, want 304", rec.Code)
	}
	key := overviewKey(authedRequest(t, cookie, http.MethodGet, "/api/v1/overview", ""))
	rt.changes.Publish(changeApps, "")
	if _, ok := rt.overviewSeen.fresh(key, etag, rt.changes.Generation(), rt.overviewSeen.seen[key].at); ok {
		t.Fatal("a publish must end the short circuit")
	}
}

func TestOverviewKeyFollowsScopeHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/mobile/overview", nil)
	base := overviewKey(req)
	for _, h := range []string{scopeTeamHeader, scopeProjectHeader} {
		scoped := req.Clone(req.Context())
		scoped.Header.Set(h, "x")
		if overviewKey(scoped) == base {
			t.Errorf("%s does not change the key", h)
		}
	}
}
