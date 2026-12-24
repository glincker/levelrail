package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func ownStaticSite(t *testing.T, db *store.DB, name, owner string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `UPDATE static_sites SET owner = ? WHERE name = ?`, owner, name); err != nil {
		t.Fatal(err)
	}
}

func seedAppGroup(t *testing.T, db *store.DB, name, project string) {
	t.Helper()
	if err := db.SaveApp(context.Background(), store.App{ID: name, Name: name, ProjectID: project, CreatedAt: "2026-10-01T00:00:00Z", UpdatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
}

// brokenAppGroups fails every group lookup.
type brokenAppGroups struct{ AppGroupLister }

func (brokenAppGroups) GetAppByName(context.Context, string) (store.App, error) {
	return store.App{}, errors.New("database is locked")
}

func TestSweepOrphanStaticSites_KeepsSitesOfAnApp(t *testing.T) {
	for name, tc := range map[string]struct {
		site, owner string
		groups      []string
		broken      bool
		removed     bool
	}{
		"owner group exists":            {site: "shop-docs", owner: "shop", groups: []string{"shop"}},
		"no owner, group may own it":    {site: "shop-docs", groups: []string{"shop"}},
		"owner group is gone":           {site: "shop-docs", owner: "shop-x", groups: []string{"shop"}, removed: true},
		"preview, own group":            {site: "shop-pr-4-docs", groups: []string{"shop-pr-4"}},
		"preview, only the parent left": {site: "shop-pr-4-docs", groups: []string{"shop"}, removed: true},
		"group lookup fails":            {site: "shop-docs", broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			rt, db := newTestRouter(t)
			rt.staticRootDir = t.TempDir()
			seedStaticSite(t, db, rt.staticRootDir, tc.site)
			ownStaticSite(t, db, tc.site, tc.owner)
			ageStaticSite(t, db, tc.site, time.Hour)
			seedLeftoverAttempt(t, db, tc.site)
			for _, g := range tc.groups {
				seedAppGroup(t, db, g, "")
			}
			if tc.broken {
				rt.appGroups = brokenAppGroups{rt.appGroups}
			}
			removed, err := rt.SweepOrphanStaticSites(ctx)
			if (err != nil) != tc.broken {
				t.Fatalf("sweep error = %v", err)
			}
			if slices.Contains(removed, tc.site) != tc.removed {
				t.Fatalf("removed = %v, want removal %v", removed, tc.removed)
			}
			if _, err := db.GetStaticSite(ctx, tc.site); (err != nil) != tc.removed {
				t.Errorf("site lookup after sweep = %v, want removal %v", err, tc.removed)
			}
			if got := attemptCount(t, db, tc.site); (got == 0) != tc.removed {
				t.Errorf("history rows = %d, want removal %v", got, tc.removed)
			}
		})
	}
}

func TestDeploySpec_StaticSiteOwnerDecides(t *testing.T) {
	const site = appA + "-docs"
	body := `{"repo_url":"https://example.com/r.git","ref":"main","services":{"docs":{"build":{"type":"static"}}}}`
	// The caller deploys app group appA, whose service appA belongs to team A.
	for name, tc := range map[string]struct {
		owner string
		seed  func(t *testing.T, f *teamFixture)
		want  int
	}{
		"own site beside another team's prefix group": {owner: appA, want: http.StatusCreated, seed: func(t *testing.T, f *teamFixture) {
			seedAppGroup(t, f.db, "a", projB)
		}},
		"site of a group with no project": {owner: "other", want: http.StatusConflict, seed: func(t *testing.T, f *teamFixture) {
			seedAppGroup(t, f.db, "other", "")
		}},
		"no owner, member service of the caller": {want: http.StatusCreated, seed: func(t *testing.T, f *teamFixture) {
			linkService(t, f.db, appA, appA)
		}},
		"no owner, member service of another team": {want: http.StatusConflict, seed: func(t *testing.T, f *teamFixture) {
			linkService(t, f.db, appA, appA)
			seedAppGroup(t, f.db, "a", projB)
			linkService(t, f.db, appB, "a")
		}},
		"no owner, group without services": {want: http.StatusConflict},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			f.rt.builder, f.rt.fetch = &fakeBuilder{}, newFakeFetch("/tmp/checkout", nil).fetch
			seedStaticSite(t, f.db, t.TempDir(), site)
			ownStaticSite(t, f.db, site, tc.owner)
			seedAppGroup(t, f.db, appA, projA)
			if tc.seed != nil {
				tc.seed(t, f)
			}
			code, got := teamDo(t, f.rt, http.MethodPost, "/api/v1/apps/"+appA+"/deploy-spec", body, withCookie(f.cookies[store.TeamRoleDeveloper]))
			if code != tc.want {
				t.Fatalf("deploy = %d %s, want %d", code, got, tc.want)
			}
		})
	}
}

func linkService(t *testing.T, db *store.DB, service, app string) {
	t.Helper()
	if err := db.UpdateServiceApp(context.Background(), service, app); err != nil {
		t.Fatal(err)
	}
}

// Two apps without a project are not the same owner.
func TestStaticSiteForeign_OwnerDecides(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedStaticSite(t, db, t.TempDir(), "a-b-c")
	seedAppGroup(t, db, "a", "")
	seedAppGroup(t, db, "a-b", "")
	ownStaticSite(t, db, "a-b-c", "a-b")
	for app, want := range map[string]bool{"a": true, "a-b": false} {
		if foreign, err := rt.staticSiteForeign(ctx, app, "a-b-c"); err != nil || foreign != want {
			t.Errorf("deploy from %s: foreign = %v, %v; want %v", app, foreign, err, want)
		}
	}
}

func TestDeleteLastService_StaticSiteOfTheApp(t *testing.T) {
	for name, tc := range map[string]struct {
		service, path string
		keeps         bool
	}{
		"last container of a mixed app": {service: "shop-api", path: "/api/v1/apps/shop-api", keeps: true},
		"the app itself":                {service: "shop", path: "/api/v1/apps/shop"},
		"whole stack":                   {service: "shop-api", path: "/api/v1/apps/shop/compose"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			rt.staticRootDir = t.TempDir()
			seedAppGroup(t, db, "shop", "")
			seedApp(t, db, tc.service)
			linkService(t, db, tc.service, "shop")
			seedStaticSite(t, db, rt.staticRootDir, "shop-docs")
			ownStaticSite(t, db, "shop-docs", "shop")
			ageStaticSite(t, db, "shop-docs", time.Hour)

			do := func(path string) int {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, path, ""))
				return rec.Code
			}
			if code := do(tc.path); code >= 300 {
				t.Fatalf("delete = %d", code)
			}
			if _, err := db.GetStaticSite(ctx, "shop-docs"); (err == nil) != tc.keeps {
				t.Fatalf("site after delete = %v, want kept %v", err, tc.keeps)
			}
			if tc.keeps {
				if removed, err := rt.SweepOrphanStaticSites(ctx); err != nil || len(removed) != 0 {
					t.Fatalf("sweep removed %v, %v; want nothing", removed, err)
				}
				if code := do("/api/v1/static-sites/shop-docs"); code != http.StatusNoContent {
					t.Fatalf("delete site = %d", code)
				}
			}
			if _, err := db.GetAppByName(ctx, "shop"); !errors.Is(err, store.ErrAppNotFound) {
				t.Errorf("app group left behind: %v", err)
			}
		})
	}
}

func TestTeardownPreviewApp_RemovesOwnedStaticSite(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	rt.staticRootDir = t.TempDir()
	seedAppGroup(t, db, "shop-pr-4", "")
	seedStaticSite(t, db, rt.staticRootDir, "shop-pr-4-docs")
	ownStaticSite(t, db, "shop-pr-4-docs", "shop-pr-4")
	if failed := rt.teardownPreviewApp(ctx, "shop-pr-4"); len(failed) > 0 {
		t.Fatalf("teardown failed: %v", failed)
	}
	if _, err := db.GetStaticSite(ctx, "shop-pr-4-docs"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("preview site survived teardown: %v", err)
	}
}

func TestHandleDeleteStaticSite_ChecksRecordedOwner(t *testing.T) {
	for denied, want := range map[string]int{"app:shop-api": http.StatusNotFound, "app:other": http.StatusNoContent} {
		t.Run(denied, func(t *testing.T) {
			rt, db := newTestRouter(t)
			bootstrapTestAdmin(t, db)
			rt.staticRootDir = t.TempDir()
			seedAppGroup(t, db, "shop", "")
			seedApp(t, db, "shop-api")
			linkService(t, db, "shop-api", "shop")
			seedStaticSite(t, db, rt.staticRootDir, "docs")
			ownStaticSite(t, db, "docs", "shop")
			user := storeUserWithAbilitiesForTest(t, db, "scoped@example.com", []string{AbilityRoot})
			attachTestPolicy(t, db, "deny-one", "Deny", "*", denied, store.PrincipalTypeUser, user.ID)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, user.ID), http.MethodDelete, "/api/v1/static-sites/docs", ""))
			if rec.Code != want {
				t.Fatalf("delete = %d %s, want %d", rec.Code, rec.Body.String(), want)
			}
		})
	}
}
