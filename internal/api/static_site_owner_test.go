package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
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

// Joining a group that only holds static sites would hand those sites to the joiner.
func TestSiteOnlyGroup_JoinNeedsTheSiteOwner(t *testing.T) {
	const compose = "services:\n  api:\n    image: nginx:1\n"
	create := `{"name":"shop","image":"nginx:1","port":80,"project_id":"%s"}`
	for name, tc := range map[string]struct {
		path, body, owner, project string
		root                       bool
		want                       int
	}{
		"create by another team":  {path: "/api/v1/apps", body: strings.Replace(create, "%s", projA, 1), owner: "shop", project: projB, want: http.StatusConflict},
		"create by the owner":     {path: "/api/v1/apps", body: strings.Replace(create, "%s", projA, 1), owner: "shop", project: projA, want: http.StatusCreated},
		"create, owner unknown":   {path: "/api/v1/apps", body: strings.Replace(create, "%s", projA, 1), project: projA, want: http.StatusConflict},
		"compose by default team": {path: "/api/v1/apps/shop/compose", body: compose, owner: "shop", project: projB, want: http.StatusConflict},
		"compose by root":         {path: "/api/v1/apps/shop/compose", body: compose, owner: "shop", project: projB, root: true, want: http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			cookie := f.cookies[store.TeamRoleDeveloper]
			if strings.HasSuffix(tc.path, "/compose") {
				abilities := store.TeamRoleAbilities(store.TeamRoleDeveloper)
				if tc.root {
					abilities = []string{AbilityRoot}
				}
				user := storeUserWithAbilitiesForTest(t, f.db, "instance@example.com", abilities)
				cookie = sessionCookieForTest(t, f.rt, user.ID)
			}
			seedAppGroup(t, f.db, "shop", tc.project)
			seedStaticSite(t, f.db, t.TempDir(), "shop-docs")
			ownStaticSite(t, f.db, "shop-docs", tc.owner)
			code, got := teamDo(t, f.rt, http.MethodPost, tc.path, tc.body, withCookie(cookie))
			if code != tc.want {
				t.Fatalf("join = %d %s, want %d", code, got, tc.want)
			}
			app, err := f.db.GetAppByName(context.Background(), "shop")
			if err != nil || app.ProjectID != tc.project {
				t.Errorf("group project = %q, %v; want %q", app.ProjectID, err, tc.project)
			}
			members, err := f.db.ListServicesByApp(context.Background(), "shop")
			if err != nil || (len(members) > 0) != (tc.want < 300) {
				t.Errorf("members = %d, %v after %d", len(members), err, code)
			}
		})
	}
}

func TestPushDeploy_RefusesSiteOnlyGroup(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedAppGroup(t, db, "shop", "")
	seedStaticSite(t, db, t.TempDir(), "shop-docs")
	ownStaticSite(t, db, "shop-docs", "shop")
	if rt.refuseForeignServiceNames(ctx, httptest.NewRecorder(), "shop", nil, []string{"shop-api"}) {
		t.Error("compose push joined a group that only holds static sites")
	}
	if err := rt.claimFanoutName(ctx, "other", "shop"); err == nil {
		t.Error("fan-out took the name of a group that only holds static sites")
	}
	if err := rt.AdmitNewServiceName(ctx, "shop"); err != nil {
		t.Errorf("redeploy of the group's own name = %v", err)
	}
}

func TestHandleDeleteStaticSite_TeamOwner(t *testing.T) {
	for name, tc := range map[string]struct {
		role, owner, project, member, deny string
		want                               int
	}{
		"group project of the team":       {role: store.TeamRoleOwner, owner: "shop", project: projA, want: http.StatusNoContent},
		"member service of the team":      {role: store.TeamRoleOwner, owner: "shop", member: appA2, want: http.StatusNoContent},
		"viewer":                          {role: store.TeamRoleViewer, owner: "shop", project: projA, want: http.StatusForbidden},
		"group project of another team":   {role: store.TeamRoleOwner, owner: "shop", project: projB, want: http.StatusForbidden},
		"member service of another team":  {role: store.TeamRoleOwner, owner: "shop", project: projA, member: appB, want: http.StatusForbidden},
		"group without a project":         {role: store.TeamRoleOwner, owner: "shop", want: http.StatusForbidden},
		"no recorded owner":               {role: store.TeamRoleOwner, project: projA, want: http.StatusForbidden},
		"explicit deny on the site":       {role: store.TeamRoleOwner, owner: "shop", project: projA, deny: "static_site:shop-docs", want: http.StatusNotFound},
		"explicit deny on the site's app": {role: store.TeamRoleOwner, owner: "shop", project: projA, deny: "app:shop-docs", want: http.StatusForbidden},
		"explicit deny on a member":       {role: store.TeamRoleOwner, owner: "shop", member: appA2, deny: "app:" + appA2, want: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			f.rt.staticRootDir = t.TempDir()
			seedAppGroup(t, f.db, "shop", tc.project)
			seedStaticSite(t, f.db, f.rt.staticRootDir, "shop-docs")
			ownStaticSite(t, f.db, "shop-docs", tc.owner)
			if tc.member != "" {
				linkService(t, f.db, tc.member, "shop")
			}
			if tc.deny != "" {
				attachTestPolicy(t, f.db, "deny-one", "Deny", "*", tc.deny, store.PrincipalTypeUser, f.members[tc.role].ID)
			}
			code, got := teamDo(t, f.rt, http.MethodDelete, "/api/v1/static-sites/shop-docs", "", withCookie(f.cookies[tc.role]))
			if code != tc.want {
				t.Fatalf("delete = %d %s, want %d", code, got, tc.want)
			}
			if _, err := f.db.GetStaticSite(context.Background(), "shop-docs"); (err != nil) != (tc.want == http.StatusNoContent) {
				t.Errorf("site after %d = %v", code, err)
			}
		})
	}
}

// An ownerless site keeps its group, so deleting the site must free the group's name.
func TestHandleDeleteStaticSite_OwnerlessFreesTheGroup(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.staticRootDir = t.TempDir()
	seedAppGroup(t, db, "shop", "")
	seedStaticSite(t, db, rt.staticRootDir, "shop-docs")
	ageStaticSite(t, db, "shop-docs", time.Hour)
	if rt.deleteAppIfOrphaned(ctx, "shop") {
		t.Fatal("group dropped while its site is live")
	}
	if removed, err := rt.SweepOrphanStaticSites(ctx); err != nil || len(removed) > 0 {
		t.Fatalf("sweep removed %v, %v", removed, err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/static-sites/shop-docs", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetAppByName(ctx, "shop"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("group left behind: %v", err)
	}
}

func TestDeleteProject_StaticOnlyGroup(t *testing.T) {
	for name, tc := range map[string]struct {
		query, deny string
		want        int
		gone        bool
	}{
		"detach is refused":    {want: http.StatusConflict},
		"cascade removes it":   {query: "?cascade=true", want: http.StatusOK, gone: true},
		"cascade keeps a deny": {query: "?cascade=true", deny: "static_site:shop-docs", want: http.StatusMultiStatus},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newTeamFixture(t)
			f.rt.staticRootDir = t.TempDir()
			const project = "proj-static"
			if err := f.db.SaveProject(ctx, store.Project{ID: project, Name: project, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.SetProjectOrganization(ctx, project, teamA); err != nil {
				t.Fatal(err)
			}
			seedAppGroup(t, f.db, "shop", project)
			seedStaticSite(t, f.db, f.rt.staticRootDir, "shop-docs")
			ownStaticSite(t, f.db, "shop-docs", "shop")
			if tc.deny != "" {
				attachTestPolicy(t, f.db, "deny-one", "Deny", "*", tc.deny, store.PrincipalTypeUser, f.members[store.TeamRoleOwner].ID)
			}
			code, got := teamDo(t, f.rt, http.MethodDelete, "/api/v1/projects/"+project+tc.query, "", withCookie(f.cookies[store.TeamRoleOwner]))
			if code != tc.want {
				t.Fatalf("delete project = %d %s, want %d", code, got, tc.want)
			}
			_, siteErr := f.db.GetStaticSite(ctx, "shop-docs")
			_, appErr := f.db.GetAppByName(ctx, "shop")
			_, projErr := f.db.TeamOfProject(ctx, project)
			if (siteErr != nil) != tc.gone || (appErr != nil) != tc.gone || (projErr != nil) != tc.gone {
				t.Errorf("after delete: site %v, group %v, project %v; want gone %v", siteErr, appErr, projErr, tc.gone)
			}
		})
	}
}

// After a move the former team must lose the static sites of the app, even once no service is left.
func TestMovedApp_FormerTeamLosesItsStaticSite(t *testing.T) {
	ctx := context.Background()
	for name, move := range map[string]struct{ method, path, body string }{
		"single": {http.MethodPut, "/api/v1/apps/" + appA2 + "/project", `{"project_id":"` + projB + `"}`},
		"bulk":   {http.MethodPost, "/api/v1/apps/bulk", `{"action":"move-to-project","value":"` + projB + `","names":["` + appA2 + `"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			f.rt.staticRootDir = t.TempDir()
			seedAppGroup(t, f.db, "shop", projA)
			seedStaticSite(t, f.db, f.rt.staticRootDir, "shop-docs")
			ownStaticSite(t, f.db, "shop-docs", "shop")
			linkService(t, f.db, appA2, "shop")
			root := storeUserWithAbilitiesForTest(t, f.db, "instance@example.com", []string{AbilityRoot})
			admin, former := withCookie(sessionCookieForTest(t, f.rt, root.ID)), withCookie(f.cookies[store.TeamRoleOwner])
			if code, got := teamDo(t, f.rt, move.method, move.path, move.body, admin); code >= 300 {
				t.Fatalf("move = %d %s", code, got)
			}
			if code, got := teamDo(t, f.rt, http.MethodDelete, "/api/v1/apps/"+appA2, "", admin); code >= 300 {
				t.Fatalf("delete last service = %d %s", code, got)
			}
			if app, err := f.db.GetAppByName(ctx, "shop"); err != nil || app.ProjectID != projB {
				t.Errorf("group project = %q, %v; want %q", app.ProjectID, err, projB)
			}
			if code, got := teamDo(t, f.rt, http.MethodDelete, "/api/v1/static-sites/shop-docs", "", former); code != http.StatusForbidden {
				t.Errorf("former team deletes the site = %d %s", code, got)
			}
			teamDo(t, f.rt, http.MethodDelete, "/api/v1/projects/"+projA+"?cascade=true", "", former)
			if _, err := f.db.GetStaticSite(ctx, "shop-docs"); err != nil {
				t.Errorf("former team removed the site: %v", err)
			}
		})
	}
}

// Deletes that take an app's static sites along must honor a deny on such a site before anything goes.
func TestWholeAppDelete_HonorsSiteDeny(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		group, method, path, body string
		want                      int
	}{
		"compose down":    {"shop", http.MethodDelete, "/api/v1/apps/shop/compose", "", http.StatusForbidden},
		"project cascade": {"shop", http.MethodDelete, "/api/v1/projects/" + projA2 + "?cascade=true", "", http.StatusMultiStatus},
		"app delete":      {appA2, http.MethodDelete, "/api/v1/apps/" + appA2, "", http.StatusForbidden},
		"bulk delete":     {appA2, http.MethodPost, "/api/v1/apps/bulk", `{"action":"delete","names":["` + appA2 + `"],"confirm_names":["` + appA2 + `"]}`, http.StatusMultiStatus},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTeamFixture(t)
			f.rt.staticRootDir = t.TempDir()
			seedAppGroup(t, f.db, tc.group, projA2)
			seedStaticSite(t, f.db, f.rt.staticRootDir, "docs")
			ownStaticSite(t, f.db, "docs", tc.group)
			linkService(t, f.db, appA2, tc.group)
			user := f.members[store.TeamRoleOwner]
			if strings.HasSuffix(tc.path, "/bulk") {
				// Bulk actions are instance wide, so no team member reaches them.
				user = storeUserWithAbilitiesForTest(t, f.db, "instance@example.com", []string{AbilityRoot})
			}
			attachTestPolicy(t, f.db, "deny-one", "Deny", "*", "static_site:docs", store.PrincipalTypeUser, user.ID)
			code, got := teamDo(t, f.rt, tc.method, tc.path, tc.body, withCookie(sessionCookieForTest(t, f.rt, user.ID)))
			if code != tc.want {
				t.Errorf("delete = %d %s, want %d", code, got, tc.want)
			}
			if _, err := f.db.GetStaticSite(ctx, "docs"); err != nil {
				t.Errorf("denied site is gone: %v", err)
			}
			if _, err := f.db.GetDesiredService(ctx, appA2); err != nil {
				t.Errorf("service went before the refusal: %v", err)
			}
		})
	}
}
