package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDomainWellKnown_SetGetDelete(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	const base = "/api/v1/apps/web/domains/app.example.com/well-known"

	call := func(method, path, body string, want int) domainWellKnownResource {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d, body = %s", method, path, rec.Code, want, rec.Body.String())
		}
		var got domainWellKnownResource
		if want == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode: %v", err)
			}
		}
		return got
	}

	got := call(http.MethodPut, base+"/security.txt", `{"content":"Contact: mailto:a@example.com\nExpires: 2999-01-01T00:00:00Z\n"}`, http.StatusOK)
	if len(got.Files) != 1 || got.Files[0].URL != "https://app.example.com/.well-known/security.txt" || got.Files[0].ExpiresAt == nil {
		t.Fatalf("after set = %+v", got)
	}
	call(http.MethodPut, base+"/security.txt", `{"content":"Contact: mailto:a@example.com\n"}`, http.StatusBadRequest)
	call(http.MethodPut, base+"/robots.txt", `{"content":"x"}`, http.StatusBadRequest)
	call(http.MethodPut, base+"/assetlinks.json", `{"content":"`+strings.Repeat("a", 200000)+`"}`, http.StatusBadRequest)
	call(http.MethodGet, "/api/v1/apps/web/domains/other.example.com/well-known", "", http.StatusNotFound)
	if got := call(http.MethodDelete, base+"/security.txt", "", http.StatusOK); len(got.Files) != 0 {
		t.Fatalf("after delete = %+v", got)
	}
}
