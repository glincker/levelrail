package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/version"
)

func TestVersionHeaderOnlyForAuthenticatedCallers(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	do := func(method, path, body string, auth func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth != nil {
			auth(req)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	session := func(r *http.Request) { r.AddCookie(cookie) }

	rec := do(http.MethodGet, "/api/v1/apps", "", session)
	if rec.Code != http.StatusOK || rec.Header().Get(headerServerVersion) != version.Version || version.Version == "" {
		t.Fatalf("session read: code %d header %q want %q", rec.Code, rec.Header().Get(headerServerVersion), version.Version)
	}

	code, tok := mintToken(t, rt, cookie, `{"name":"vh","abilities":["read"]}`)
	if code != http.StatusCreated {
		t.Fatalf("mint = %d", code)
	}
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok.Token) }
	if rec := do(http.MethodGet, "/api/v1/apps", "", bearer); rec.Header().Get(headerServerVersion) != version.Version {
		t.Fatalf("bearer read header = %q", rec.Header().Get(headerServerVersion))
	}
	// A valid caller without the ability gets 403 and no version.
	if rec := do(http.MethodPost, "/api/v1/apps", `{}`, bearer); rec.Code != http.StatusForbidden || rec.Header().Get(headerServerVersion) != "" {
		t.Fatalf("403: code %d header %q", rec.Code, rec.Header().Get(headerServerVersion))
	}

	if rec := do(http.MethodGet, "/api/v1/apps", "", nil); rec.Code != http.StatusUnauthorized || rec.Header().Get(headerServerVersion) != "" {
		t.Fatalf("anonymous 401: code %d header %q", rec.Code, rec.Header().Get(headerServerVersion))
	}
	badTok := func(r *http.Request) { r.Header.Set("Authorization", "Bearer lr_nope") }
	if rec := do(http.MethodGet, "/api/v1/apps", "", badTok); rec.Code != http.StatusUnauthorized || rec.Header().Get(headerServerVersion) != "" {
		t.Fatalf("bad token: code %d header %q", rec.Code, rec.Header().Get(headerServerVersion))
	}
	for _, p := range []string{"/healthz", "/api/v1/auth/login"} {
		if rec := do(http.MethodGet, p, "", nil); rec.Header().Get(headerServerVersion) != "" {
			t.Fatalf("%s leaked version header", p)
		}
	}

	rec = do(http.MethodPost, "/api/v1/auth/tokens", `{"name":"vh2","abilities":["read"]}`, session)
	if rec.Code >= 300 || rec.Header().Get(headerServerVersion) != version.Version {
		t.Fatalf("write route: code %d header %q", rec.Code, rec.Header().Get(headerServerVersion))
	}
}
