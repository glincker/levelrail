package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store"
)

func saveSearchSite(t *testing.T, db *store.DB, name string, domains ...string) {
	t.Helper()
	if err := db.SaveStaticSite(context.Background(), store.StaticSite{Name: name, Domains: domains, RootDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
}

func saveSearchTask(t *testing.T, db *store.DB, id, app, name string) {
	t.Helper()
	task := store.ScheduledTask{ID: id, ServiceName: app, Name: name, Command: []string{"dump", "--password=wombat-secret"}, Schedule: "0 3 * * *", Enabled: true}
	if err := db.SaveScheduledTask(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func searchRefsAs(t *testing.T, rt *Router, cookie *http.Cookie, q string) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/search?limit=100&q="+url.QueryEscape(q), ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q = %d %s", q, rec.Code, rec.Body.String())
	}
	var out searchResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.refs()
}

func TestSearch_FindsStaticSitesDomainsAndScheduledTasks(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedSearchApps(t, db, "shop")
	saveSearchSite(t, db, "shop", "docs.zebra.test")
	saveSearchTask(t, db, "task-1", "shop", "nightly-export")
	saveSearchTask(t, db, "task-2", "shop", oneShotTaskNamePrefix+"nightly-once")

	for q, want := range map[string][]string{
		"shop":           {"app:shop", "static-site:shop"},
		"docs.zebra":     {"static-site:shop", "domain:docs.zebra.test"},
		"nightly export": {"scheduled-task:task-1"},
	} {
		got := searchRefsAs(t, rt, cookie, q)
		for _, ref := range want {
			if !slices.Contains(got, ref) {
				t.Errorf("search %q lacks %q: %v", q, ref, got)
			}
		}
		if slices.Contains(got, "scheduled-task:task-2") {
			t.Errorf("search %q returned a one-shot task: %v", q, got)
		}
	}
	if got := searchRefsAs(t, rt, cookie, "kind:scheduled-task wombat"); len(got) != 0 {
		t.Errorf("a task command was indexed: %v", got)
	}
	// The provider authz test only covers a provider that has a doc.
	for _, p := range rt.searchService().Providers() {
		if p.Kind() != search.KindStaticSite && p.Kind() != search.KindScheduledTask {
			continue
		}
		docs, err := p.Docs(context.Background())
		if err != nil || len(docs) != 1 {
			t.Fatalf("provider %s = %d docs, %v", p.Kind(), len(docs), err)
		}
	}
}

func TestSearch_StaticSitesAndTasksFollowTeamVisibility(t *testing.T) {
	f := newTeamFixture(t)
	seedAppGroup(t, f.db, "shop-b", projB)
	saveSearchSite(t, f.db, appA, "a.zebra.test")
	saveSearchSite(t, f.db, appB, "b.zebra.test")
	saveSearchSite(t, f.db, "zebra-docs", "owned.zebra.test")
	ownStaticSite(t, f.db, "zebra-docs", "shop-b")
	saveSearchTask(t, f.db, "task-a", appA, "zebra-export-a")
	saveSearchTask(t, f.db, "task-b", appB, "zebra-export-b")

	for _, role := range allTeamRoles {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[role], http.MethodGet, "/api/v1/static-sites", ""))
		var listed []staticSiteResource
		if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
			t.Fatalf("%s list static sites = %d %s", role, rec.Code, rec.Body.String())
		}
		var want, got []string
		for _, s := range listed {
			want = append(want, "static-site:"+s.Name)
			for _, d := range s.Domains {
				want = append(want, "domain:"+d)
			}
		}
		for _, q := range []string{"zebra", "kind:static-site", "kind:domain zebra", "kind:scheduled-task zebra"} {
			for _, ref := range searchRefsAs(t, f.rt, f.cookies[role], q) {
				if ref == "static-site:"+appB || ref == "domain:b.zebra.test" || ref == "scheduled-task:task-b" {
					t.Errorf("%s searching %q saw team B's %q", role, q, ref)
				}
				if strings.HasPrefix(ref, "static-site:") || strings.HasPrefix(ref, "domain:") {
					got = append(got, ref)
				}
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		if got = slices.Compact(got); !slices.Equal(got, want) {
			t.Errorf("%s: search shows %v, the static site list shows %v", role, got, want)
		}
		if !slices.Contains(searchRefsAs(t, f.rt, f.cookies[role], "kind:scheduled-task zebra"), "scheduled-task:task-a") {
			t.Errorf("%s cannot find its own team's task", role)
		}
	}
}

func TestSearch_DenyPolicyHidesStaticSiteAndTask(t *testing.T) {
	rt, db := newTestRouter(t)
	seedSearchApps(t, db, "secret-shop")
	saveSearchSite(t, db, "secret-shop", "secret.zebra.test")
	saveSearchTask(t, db, "task-s", "secret-shop", "zebra-export")
	reader := seedMatrixToken(t, db, "reader", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-secret", "Deny", "*", "app:secret-shop", store.PrincipalTypeToken, "reader")

	for _, q := range []string{"zebra", "secret", "secrt-shop"} {
		for _, ref := range doSearch(t, rt, reader, q, "").refs() {
			if strings.Contains(ref, "secret-shop") || strings.Contains(ref, "secret.zebra") || ref == "scheduled-task:task-s" {
				t.Errorf("denied token searching %q saw %q", q, ref)
			}
		}
	}
}

func TestSearch_SiteAndBackingAppDomainFollowsTheSiteList(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppGroup(t, db, "docs", "")
	for _, svc := range []store.DesiredService{
		{Name: "docs", AppID: "docs", Image: "img:v1", Port: 3000, Domains: []string{"docs.zebra.test"}},
		{Name: "api", AppID: "docs", Image: "img:v1", Port: 3000},
	} {
		if err := db.SaveDesiredService(context.Background(), svc); err != nil {
			t.Fatal(err)
		}
	}
	saveSearchSite(t, db, "docs", "docs.zebra.test")

	for id, tc := range map[string]struct {
		deny   string
		listed bool
	}{
		"deny-member": {deny: "app:api", listed: true},
		"deny-site":   {deny: "app:docs"},
	} {
		tok := seedMatrixToken(t, db, id, []string{AbilityRead})
		attachTestPolicy(t, db, id, "Deny", "*", tc.deny, store.PrincipalTypeToken, id)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/static-sites", nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		var sites []staticSiteResource
		if err := json.Unmarshal(rec.Body.Bytes(), &sites); err != nil {
			t.Fatalf("%s list static sites = %d %s", id, rec.Code, rec.Body.String())
		}
		if (len(sites) == 1) != tc.listed {
			t.Fatalf("%s: static site list = %v", id, sites)
		}

		var want []string
		if tc.listed {
			want = []string{"domain:docs.zebra.test"}
		}
		if got := doSearch(t, rt, tok, "kind:domain zebra").refs(); !slices.Equal(got, want) {
			t.Errorf("%s: domains = %v, want %v", id, got, want)
		}
	}
}
