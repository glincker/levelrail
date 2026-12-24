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
