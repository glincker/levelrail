package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestNormalizeFunctionPath(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{"hello", "/hello", false},
		{"/hello/", "/hello", false},
		{" /a/b ", "/a/b", false},
		{"/", "", true},
		{"", "", true},
	}
	for _, tc := range tests {
		got, err := normalizeFunctionPath(tc.in)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("normalizeFunctionPath(%q) = %q, %v; want %q err=%v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestUpsertFunctionRuleOrder(t *testing.T) {
	mk := func(name, path string) trafficpolicy.Forwarder {
		return trafficpolicy.Forwarder{Name: name, Match: trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: path}}
	}
	rules := []trafficpolicy.Forwarder{mk("", "/plain"), mk("function:a", "/a")}
	got := upsertFunctionRule(rules, mk("function:b", "/a/deep"))
	want := []string{"/a/deep", "/a", "/plain"}
	for i, w := range want {
		if got[i].Match.Path != w {
			t.Fatalf("order = %+v, want %v", got, want)
		}
	}
	again := upsertFunctionRule(got, mk("function:b", "/a/deep"))
	if len(again) != len(got) {
		t.Fatalf("same function and path must replace, got %d rules", len(again))
	}
}

func TestFunctionRouteLifecycle(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, s := range []store.DesiredService{
		{Name: "site", Image: "nginx:1", Port: 80, Domains: []string{"example.com"}},
		{Name: "fn", Image: "nginx:1", Port: 80},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}

	if rec := do(http.MethodPut, "/api/v1/functions/fn/route", `{"domain":"nope.example.org","path":"/hi"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unowned domain = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/api/v1/functions/fn/route", `{"domain":"example.com","path":"/hi"}`); rec.Code != http.StatusOK {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
	}
	rec := do(http.MethodGet, "/api/v1/functions/fn/route", "")
	var got functionRoutesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Routes) != 1 || got.Routes[0] != (FunctionRoute{Domain: "example.com", Path: "/hi", StripPrefix: true}) {
		t.Fatalf("routes = %+v", got.Routes)
	}
	rec = do(http.MethodDelete, "/api/v1/functions/fn/route?domain=example.com", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	got = functionRoutesResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Routes) != 0 {
		t.Fatalf("after delete routes = %+v err=%v", got.Routes, err)
	}
}

func TestFunctionRouteNeedsDeployOnDomainOwner(t *testing.T) {
	rt, db := newTestRouter(t)
	token := seedLinkTargets(t, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for domain, want := range map[string]int{
		"api.example.com":     http.StatusOK,
		"hidden.example.com":  http.StatusNotFound,
		"foreign.example.com": http.StatusNotFound,
		"nobody.example.com":  http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPut, "/api/v1/functions/fn/route", `{"domain":"`+domain+`","path":"/hi"}`, token))
		if rec.Code != want || (want == http.StatusNotFound && !strings.Contains(rec.Body.String(), "is not attached to any app")) {
			t.Errorf("%s = %d %s, want %d", domain, rec.Code, rec.Body.String(), want)
		}
		if _, found, err := db.GetDomainTrafficPolicy(t.Context(), domain, trafficpolicy.KindForwarders); err != nil || found != (want == http.StatusOK) {
			t.Errorf("%s stored = %v %v", domain, found, err)
		}
	}
}

func TestFunctionRouteListAndDeleteNeedDomainOwner(t *testing.T) {
	rt, db := newTestRouter(t)
	token := seedLinkTargets(t, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	seed := func(domain string) {
		t.Helper()
		spec := `{"rules":[{"name":"function:fn","match":{"kind":"prefix","path":"/hi"},"action":"app","app":"fn"}]}`
		if err := db.SetDomainTrafficPolicy(t.Context(), domain, trafficpolicy.KindForwarders, []byte(spec)); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(domain string) bool {
		t.Helper()
		_, found, err := db.GetDomainTrafficPolicy(t.Context(), domain, trafficpolicy.KindForwarders)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	do := func(method, query string) (int, string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(method, "/api/v1/functions/fn/route"+query, "", token))
		return rec.Code, rec.Body.String()
	}

	seed("foreign.example.com")
	if code, body := do(http.MethodGet, ""); code != http.StatusNotFound || strings.Contains(body, "foreign") {
		t.Fatalf("list with only a hidden route = %d %s", code, body)
	}
	seed("hidden.example.com")
	seed("api.example.com")
	if code, body := do(http.MethodGet, ""); code != http.StatusOK || !strings.Contains(body, "api.example.com") || strings.Contains(body, "foreign") {
		t.Fatalf("list = %d %s", code, body)
	}
	for _, query := range []string{"", "?domain=hidden.example.com", "?domain=foreign.example.com", "?domain=nobody.example.com"} {
		if code, body := do(http.MethodDelete, query); code != http.StatusNotFound {
			t.Errorf("delete %q = %d %s, want 404", query, code, body)
		}
	}
	for _, domain := range []string{"hidden.example.com", "foreign.example.com", "api.example.com"} {
		if !stored(domain) {
			t.Errorf("a refused delete removed the route on %s", domain)
		}
	}
	if code, body := do(http.MethodDelete, "?domain=api.example.com"); code != http.StatusOK || strings.Contains(body, "hidden") || stored("api.example.com") {
		t.Fatalf("delete on an allowed domain = %d %s", code, body)
	}
}
