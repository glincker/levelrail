package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func demoCacheProbe(e *demoTestEnv, target string, cookie *http.Cookie, next http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.rt.demoServeCached(rec, req, next)
	return rec
}

func TestDemoCacheRules(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		target    string
		anonymous bool
		header    map[string]string
		status    int
		wantCalls int
	}{
		{name: "visitor read is cached", target: "/api/v1/apps", wantCalls: 1},
		{name: "anonymous is never served from cache", target: "/api/v1/apps", anonymous: true, wantCalls: 2},
		{name: "auth routes are skipped", target: "/api/v1/auth/session", wantCalls: 2},
		{name: "set-cookie is not stored", target: "/api/v1/apps", header: map[string]string{"Set-Cookie": "a=b"}, wantCalls: 2},
		{name: "no-store is not stored", target: "/api/v1/apps", header: map[string]string{"Cache-Control": "no-store"}, wantCalls: 2},
		{name: "streams are not stored", target: "/api/v1/apps", header: map[string]string{"Content-Type": "text/event-stream"}, wantCalls: 2},
		{name: "errors are not stored", target: "/api/v1/apps", status: http.StatusInternalServerError, wantCalls: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newDemoTestEnv(t)
			cookie := e.cookie
			if tc.anonymous {
				cookie = nil
			}
			calls := 0
			next := func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = io.WriteString(w, `{"n":`+strconv.Itoa(calls)+`}`)
			}
			demoCacheProbe(e, tc.target, cookie, next)
			second := demoCacheProbe(e, tc.target, cookie, next)
			if calls != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", calls, tc.wantCalls)
			}
			if want := `{"n":` + strconv.Itoa(tc.wantCalls) + `}`; second.Body.String() != want {
				t.Fatalf("body = %s, want %s", second.Body.String(), want)
			}
		})
	}
}

func TestDemoCacheExpiryAndBounds(t *testing.T) {
	t.Parallel()
	e := newDemoTestEnv(t)
	now := time.Now()
	c := e.rt.demo.cache
	c.now = func() time.Time { return now }
	c.maxEntries = 3
	calls := 0
	next := func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}
	for i := range 10 {
		demoCacheProbe(e, "/api/v1/apps?i="+strconv.Itoa(i), e.cookie, next)
	}
	if got := len(c.entries); got > 3 {
		t.Fatalf("entries = %d, want at most 3", got)
	}
	demoCacheProbe(e, "/api/v1/nodes", e.cookie, next)
	now = now.Add(c.ttl + time.Second)
	demoCacheProbe(e, "/api/v1/nodes", e.cookie, next)
	if calls != 12 {
		t.Fatalf("calls = %d, want 12 (expired entry reloads)", calls)
	}
}

func TestDemoCacheThroughRouter(t *testing.T) {
	t.Parallel()
	e := newDemoTestEnv(t)
	if e.rt.DemoActive(time.Minute) {
		t.Fatal("active before any visitor request")
	}
	first := e.do(http.MethodGet, "/api/v1/apps", nil)
	second := e.do(http.MethodGet, "/api/v1/apps", nil)
	if first.Code != http.StatusOK || second.Header().Get(demoCacheHeader) != "hit" {
		t.Fatalf("status = %d, cache header = %q, want 200 then hit", first.Code, second.Header().Get(demoCacheHeader))
	}
	revalidated := e.do(http.MethodGet, "/api/v1/apps", func(r *http.Request) { r.Header.Set("If-None-Match", second.Header().Get("ETag")) })
	if revalidated.Code != http.StatusNotModified {
		t.Fatalf("revalidation status = %d, want 304", revalidated.Code)
	}
	anon := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", anon.Code)
	}
	if !e.rt.DemoActive(time.Minute) {
		t.Fatal("not active after a visitor request")
	}
}
