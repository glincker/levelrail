package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestExternalApps(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	if err := db.SaveProject(ctx, Project{ID: "p1", Name: "Home"}); err != nil {
		t.Fatal(err)
	}
	a := ExternalApp{Name: "blog", ComposeProject: "blog", Record: `{"v":1}`}
	if err := db.PutExternalApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.SetExternalAppProject(ctx, "blog", "p1"); err != nil {
		t.Fatal(err)
	}
	a.Record = `{"v":2}`
	if err := db.PutExternalApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetExternalApp(ctx, "blog"); err != nil || got.ProjectID != "p1" || got.Record != a.Record {
		t.Fatalf("claiming again must refresh the record and keep the project: %+v, %v", got, err)
	}
	if err := db.PutExternalApp(ctx, ExternalApp{Name: "blog", ContainerName: "blog", Record: "{}"}); !errors.Is(err, ErrExternalAppExists) {
		t.Fatalf("same name, other containers: %v", err)
	}
	if err := db.DeleteProject(ctx, "p1"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetExternalApp(ctx, "blog"); err != nil || got.ProjectID != "" {
		t.Fatalf("deleting a project must keep the app: %+v, %v", got, err)
	}
	if err := db.DeleteExternalApp(ctx, "blog"); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteExternalApp(ctx, "blog"); !errors.Is(err, ErrExternalAppNotFound) {
		t.Fatalf("second release: %v", err)
	}
}

func TestExternalAppsMigrationCarriesNotes(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	for name, notes := range map[string]string{
		"blog": `{"name":"blog","containers":[{"name":"blog-web-1","compose_project":"blog"}]}`,
		"solo": `{"name":"solo","containers":[{"name":"/solo"}]}`,
		"bad":  `not json`,
	} {
		if err := db.SetResourceNotes(ctx, "adopted", name, ResourceNotes{Notes: notes}); err != nil {
			t.Fatal(err)
		}
	}
	src, err := os.ReadFile("migrations/3960_external_apps.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, string(src[strings.Index(string(src), "INSERT INTO"):])); err != nil {
		t.Fatal(err)
	}
	apps, err := db.ListExternalApps(ctx)
	if err != nil || len(apps) != 2 || apps[0].ComposeProject != "blog" || apps[0].ContainerName != "" || apps[1].ContainerName != "solo" {
		t.Fatalf("carried apps = %+v, %v", apps, err)
	}
}
