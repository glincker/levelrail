package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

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

func TestFunctionRouteRemovableAfterTheFunctionIsDeleted(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "site", Image: "nginx:1", Port: 80, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	spec := `{"rules":[{"name":"function:fn","match":{"kind":"prefix","path":"/hi"},"action":"app","app":"fn"}]}`
	if err := db.SetDomainTrafficPolicy(t.Context(), "example.com", trafficpolicy.KindForwarders, []byte(spec)); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/functions/fn/route", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	if _, found, err := db.GetDomainTrafficPolicy(t.Context(), "example.com", trafficpolicy.KindForwarders); err != nil || found {
		t.Fatalf("orphaned route stored = %v %v", found, err)
	}
}

// orphanedFunctionRouteRouter has a rule for the deleted function fn on the domain of the app site.
func orphanedFunctionRouteRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "site", Image: "nginx:1", Port: 80, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	spec := `{"rules":[{"name":"function:fn","match":{"kind":"prefix","path":"/hi"},"action":"app","app":"fn"}]}`
	if err := db.SetDomainTrafficPolicy(t.Context(), "example.com", trafficpolicy.KindForwarders, []byte(spec)); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}

func TestDeletedFunctionRouteRemovableByDomain(t *testing.T) {
	rt, db, cookie := orphanedFunctionRouteRouter(t)
	for _, tc := range []struct {
		domain string
		want   int
	}{{"other.example", http.StatusNotFound}, {"example.com", http.StatusOK}} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/functions/fn/route?domain="+tc.domain, ""))
		if rec.Code != tc.want {
			t.Fatalf("delete on %s = %d %s, want %d", tc.domain, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if _, found, err := db.GetDomainTrafficPolicy(t.Context(), "example.com", trafficpolicy.KindForwarders); err != nil || found {
		t.Fatalf("orphaned route stored = %v %v", found, err)
	}
}

func TestFunctionRouteDeleteWaitsForNameLock(t *testing.T) {
	rt, db, cookie := orphanedFunctionRouteRouter(t)
	req := authedRequest(t, cookie, http.MethodDelete, "/api/v1/functions/fn/route", "")
	unlock := lockAppName("fn")
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		done <- rec.Code
	}()
	select {
	case code := <-done:
		unlock()
		t.Fatalf("route delete = %d while the function name was locked", code)
	case <-time.After(200 * time.Millisecond):
	}
	_, found, err := db.GetDomainTrafficPolicy(t.Context(), "example.com", trafficpolicy.KindForwarders)
	unlock()
	if err != nil || !found {
		t.Fatalf("route during the lock = %v %v, want it kept", found, err)
	}
	if code := <-done; code != http.StatusOK {
		t.Fatalf("route delete = %d, want 200", code)
	}
}

func TestDeleteFunctionRemovesAndUndoRestoresRoutes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		moved    bool
		restored bool
	}{{"same owner", false, true}, {"domain left its app", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := orphanedFunctionRouteRouter(t)
			ctx := t.Context()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
				t.Fatal(err)
			}
			stored := func() bool {
				_, found, err := db.GetDomainTrafficPolicy(ctx, "example.com", trafficpolicy.KindForwarders)
				if err != nil {
					t.Fatal(err)
				}
				return found
			}
			if got := secretsDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/fn", ""); got != http.StatusNoContent {
				t.Fatalf("delete = %d", got)
			}
			if stored() {
				t.Fatal("route left behind by the delete")
			}
			if tc.moved {
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "site", Image: "nginx:1", Port: 80}); err != nil {
					t.Fatal(err)
				}
			}
			if got := secretsDo(t, rt, cookie, http.MethodPost, "/api/v1/recently-deleted/app/fn/restore", `{"confirm":"fn"}`); got != http.StatusOK {
				t.Fatalf("restore = %d", got)
			}
			if got := stored(); got != tc.restored {
				t.Fatalf("route after restore = %v, want %v", got, tc.restored)
			}
		})
	}
}

func TestRestoreDeletedFunctionKeepsItsFunctionSettings(t *testing.T) {
	rt, db, cookie := orphanedFunctionRouteRouter(t)
	ctx, now := t.Context(), time.Now()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "fn", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	portWake := false
	if err := errors.Join(
		db.SetAppSleepIdle(ctx, "fn", 7, now),
		db.SetAppSleepHold(ctx, "fn", true, now),
		db.SetAppSleepWakingScreen(ctx, "fn", store.WakingScreenNever, now),
		db.SetAppSleepMode(ctx, "fn", store.SleepModeNap, now),
		db.SetAppSleepOptions(ctx, "fn", []string{"/healthz"}, &portWake, now),
	); err != nil {
		t.Fatal(err)
	}
	want, err := db.GetAppSleep(ctx, "fn")
	if err != nil {
		t.Fatal(err)
	}
	if got := secretsDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/fn", ""); got != http.StatusNoContent {
		t.Fatalf("delete = %d", got)
	}
	if got := secretsDo(t, rt, cookie, http.MethodPost, "/api/v1/recently-deleted/app/fn/restore", `{"confirm":"fn"}`); got != http.StatusOK {
		t.Fatalf("restore = %d", got)
	}
	got, err := db.GetAppSleep(ctx, "fn")
	if err != nil {
		t.Fatal(err)
	}
	got.Since, want.Since = time.Time{}, time.Time{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sleep after restore = %+v, want %+v", got, want)
	}
}
