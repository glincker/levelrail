package store

import (
	"context"
	"testing"
)

func TestStaticSiteOwner_KeptByOwnerlessSaveAndBlocksClaim(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"shop", "empty"} {
		if err := db.SaveApp(ctx, App{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	// The second save is a rollback or a published held build, which knows no owner.
	for _, owner := range []string{"shop", ""} {
		if err := db.SaveStaticSite(ctx, StaticSite{Name: "shop-docs", RootDir: "/srv/docs", Owner: owner}); err != nil {
			t.Fatal(err)
		}
	}
	site, err := db.GetStaticSite(ctx, "shop-docs")
	if err != nil || site.Owner != "shop" {
		t.Fatalf("site = %+v, %v; want owner shop", site, err)
	}
	if err := db.SaveProject(ctx, Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"shop": "", "empty": "p1"} {
		if err := db.ClaimApp(ctx, id, "p1"); err != nil {
			t.Fatal(err)
		}
		if app, err := db.GetApp(ctx, id); err != nil || app.ProjectID != want {
			t.Errorf("app %s project = %q, %v; want %q", id, app.ProjectID, err, want)
		}
	}
}

// A row from before the owner column keeps every group that may have deployed it.
func TestDeleteAppIfOrphaned_KeepsGroupOfOwnerlessSite(t *testing.T) {
	for name, tc := range map[string]struct {
		app, site string
		service   bool
		kept      bool
	}{
		"group may own the site":     {app: "shop", site: "shop-docs", kept: true},
		"name only shares a prefix":  {app: "shop", site: "shopping-docs"},
		"preview of the group":       {app: "shop", site: "shop-pr-4-docs"},
		"site of a preview group":    {app: "shop-pr-4", site: "shop-pr-4-docs", kept: true},
		"site belongs to an own app": {app: "shop", site: "shop-docs", service: true},
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			if err := db.SaveApp(ctx, App{ID: tc.app, Name: tc.app}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveProject(ctx, Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveStaticSite(ctx, StaticSite{Name: tc.site, RootDir: "/srv/docs"}); err != nil {
				t.Fatal(err)
			}
			if tc.service {
				if err := db.SaveDesiredService(ctx, DesiredService{Name: tc.site, Image: "nginx:1", Port: 80}); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.ClaimApp(ctx, tc.app, "p1"); err != nil {
				t.Fatal(err)
			}
			if app, err := db.GetApp(ctx, tc.app); err != nil || (app.ProjectID == "") != tc.kept {
				t.Errorf("project after claim = %q, %v; want claim refused %v", app.ProjectID, err, tc.kept)
			}
			if gone, err := db.DeleteAppIfOrphaned(ctx, tc.app); err != nil || gone == tc.kept {
				t.Errorf("deleted = %v, %v; want kept %v", gone, err, tc.kept)
			}
		})
	}
}

// Static sites follow the group's project once no service is left, so it must track the members.
func TestAppProject_FollowsItsMembers(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"p1", "p2"} {
		must(db.SaveProject(ctx, Project{ID: p, Name: p, CreatedAt: "2026-10-01T00:00:00Z"}))
	}
	must(db.SaveApp(ctx, App{ID: "shop", Name: "shop", ProjectID: "p1"}))
	for _, s := range []string{"shop-api", "shop-web"} {
		must(db.SaveDesiredService(ctx, DesiredService{Name: s, Image: "nginx:1", Port: 80}))
		must(db.UpdateServiceApp(ctx, s, "shop"))
	}
	want := func(step, project string) {
		t.Helper()
		if app, err := db.GetApp(ctx, "shop"); err != nil || app.ProjectID != project {
			t.Errorf("%s: project = %q, %v; want %q", step, app.ProjectID, err, project)
		}
	}
	must(db.UpdateServiceProject(ctx, "shop-api", "p2"))
	want("members differ", "")
	must(db.UpdateServiceProject(ctx, "shop-web", "p2"))
	want("all moved", "p2")
	must(db.UpdateServiceProject(ctx, "shop-web", "p1"))
	must(db.DeleteDesiredService(ctx, "shop-api"))
	must(db.DeleteDesiredService(ctx, "shop-web"))
	want("last member deleted", "p1")
}

// A retained deploy copy records no project, and its deploy URL row may go before the copy does.
func TestAppProject_KeptWhenRetainedCopyIsDeletedLast(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveProject(ctx, Project{ID: "p1", Name: "p1", CreatedAt: "2026-10-01T00:00:00Z"}))
	must(db.SaveApp(ctx, App{ID: "shop", Name: "shop"}))
	for _, s := range []string{"shop-api", "shop-api-copy"} {
		must(db.SaveDesiredService(ctx, DesiredService{Name: s, Image: "nginx:1", Port: 80}))
		must(db.UpdateServiceApp(ctx, s, "shop"))
	}
	must(db.SaveApp(ctx, App{ID: "shop", Name: "shop", ProjectID: "p1"}))
	must(db.DeleteDesiredService(ctx, "shop-api"))
	must(db.DeleteDesiredService(ctx, "shop-api-copy"))
	if app, err := db.GetApp(ctx, "shop"); err != nil || app.ProjectID != "p1" {
		t.Errorf("project = %q, %v; want p1", app.ProjectID, err)
	}
}
