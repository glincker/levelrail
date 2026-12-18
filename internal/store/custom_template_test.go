package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func newTestCustomTemplate() CustomTemplate {
	return CustomTemplate{
		ID:          "custom-abc123",
		Name:        "My stack",
		Description: "web + redis, saved from production",
		Compose:     "version: \"3.8\"\nservices:\n  web:\n    image: myorg/web:1.0.0\n",
		SourceApp:   "production",
		CreatedBy:   "user_1",
		CreatedAt:   "2026-10-01T00:00:00Z",
		UpdatedAt:   "2026-10-01T00:00:00Z",
	}
}

func TestSaveAndGetCustomTemplate(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := newTestCustomTemplate()
	want.Variables = []string{"APP_DOMAIN", "ADMIN_EMAIL"}
	if err := db.SaveCustomTemplate(ctx, want); err != nil {
		t.Fatalf("SaveCustomTemplate() error = %v", err)
	}

	got, err := db.GetCustomTemplate(ctx, want.ID)
	if err != nil {
		t.Fatalf("GetCustomTemplate() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetCustomTemplate() = %+v, want %+v", got, want)
	}
}

func TestGetCustomTemplate_NotFound(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	_, err := db.GetCustomTemplate(ctx, "custom-missing")
	if !errors.Is(err, ErrCustomTemplateNotFound) {
		t.Errorf("GetCustomTemplate() error = %v, want ErrCustomTemplateNotFound", err)
	}
}

func TestListCustomTemplates(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if got, err := db.ListCustomTemplates(ctx); err != nil || len(got) != 0 {
		t.Fatalf("ListCustomTemplates() on empty store = %v, %v, want empty slice, nil error", got, err)
	}

	first := newTestCustomTemplate()
	second := newTestCustomTemplate()
	second.ID, second.Name, second.CreatedAt = "custom-def456", "Another stack", "2026-10-01T00:00:01Z"

	if err := db.SaveCustomTemplate(ctx, first); err != nil {
		t.Fatalf("SaveCustomTemplate(first) error = %v", err)
	}
	if err := db.SaveCustomTemplate(ctx, second); err != nil {
		t.Fatalf("SaveCustomTemplate(second) error = %v", err)
	}

	got, err := db.ListCustomTemplates(ctx)
	if err != nil {
		t.Fatalf("ListCustomTemplates() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListCustomTemplates() returned %d templates, want 2", len(got))
	}
	if got[0].ID != first.ID || got[1].ID != second.ID {
		t.Errorf("ListCustomTemplates() order = [%s, %s], want oldest-first [%s, %s]", got[0].ID, got[1].ID, first.ID, second.ID)
	}
}

func TestDeleteCustomTemplate(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := newTestCustomTemplate()
	if err := db.SaveCustomTemplate(ctx, want); err != nil {
		t.Fatalf("SaveCustomTemplate() error = %v", err)
	}

	if err := db.DeleteCustomTemplate(ctx, want.ID); err != nil {
		t.Fatalf("DeleteCustomTemplate() error = %v", err)
	}

	if _, err := db.GetCustomTemplate(ctx, want.ID); !errors.Is(err, ErrCustomTemplateNotFound) {
		t.Errorf("GetCustomTemplate() after delete error = %v, want ErrCustomTemplateNotFound", err)
	}
}

func TestDeleteCustomTemplate_NotFound(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.DeleteCustomTemplate(ctx, "custom-missing"); !errors.Is(err, ErrCustomTemplateNotFound) {
		t.Errorf("DeleteCustomTemplate() error = %v, want ErrCustomTemplateNotFound", err)
	}
}

// A row saved before 3950 migrates with empty team columns and reads back as the default team's.
func TestCustomTemplate_UpgradeKeepsOldRow(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3949))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO custom_templates (id, name, compose, created_at, updated_at) VALUES ('custom-old', 'Old', 'services: {}', 'now', 'now')`,
		`INSERT INTO organizations (id, name, created_at) VALUES ('org_x', 'x', 'now')`,
		`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_x', 'px', 'now', 'org_x')`,
		`INSERT INTO apps (id, name, project_id, created_at, updated_at) VALUES ('shop', 'shop', 'proj_x', '2026-01-01T00:00:00Z', 'now')`,
		`INSERT INTO desired_services (name, image, port, project_id, app_id, updated_at) VALUES ('shop', 'nginx:1', 80, 'proj_x', 'shop', 'now')`,
		`INSERT INTO custom_templates (id, name, compose, source_app, created_at, updated_at) VALUES ('custom-shop', 'Shop', 'services: {}', 'shop', '2026-02-01T00:00:00Z', 'now')`,
		`INSERT INTO apps (id, name, project_id, created_at, updated_at) VALUES ('app_suite', 'suite', 'proj_x', '2026-01-01T00:00:00Z', 'now')`,
		`INSERT INTO desired_services (name, image, port, project_id, app_id, updated_at) VALUES ('suite-web', 'nginx:1', 80, 'proj_x', 'app_suite', 'now'), ('suite-db', 'pg:1', 5432, 'proj_x', 'app_suite', 'now')`,
		`INSERT INTO custom_templates (id, name, compose, source_app, created_at, updated_at) VALUES ('custom-suite', 'Suite', 'services: {}', 'suite', '2026-02-01T00:00:00Z', 'now')`,
		`INSERT INTO apps (id, name, project_id, created_at, updated_at) VALUES ('reborn', 'reborn', 'proj_x', '2026-03-01T00:00:00Z', 'now')`,
		`INSERT INTO desired_services (name, image, port, project_id, app_id, updated_at) VALUES ('reborn', 'nginx:1', 80, 'proj_x', 'reborn', 'now')`,
		`INSERT INTO custom_templates (id, name, compose, source_app, created_at, updated_at) VALUES ('custom-reborn', 'Reborn', 'services: {}', 'reborn', '2026-02-01T00:00:00Z', 'now')`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	_ = old.Close()
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	got, err := cur.GetCustomTemplate(ctx, "custom-old")
	if err != nil || got.TeamID != "" || got.SourceProjectID != "" {
		t.Fatalf("old row = %+v, %v", got, err)
	}
	if got, err = cur.GetCustomTemplate(ctx, "custom-shop"); err != nil || got.TeamID != "org_x" || got.SourceProjectID != "proj_x" {
		t.Fatalf("backfilled row = %+v, %v", got, err)
	}
	if got, err = cur.GetCustomTemplate(ctx, "custom-suite"); err != nil || got.TeamID != "org_x" || got.SourceProjectID != "proj_x" {
		t.Fatalf("multi service app row = %+v, %v", got, err)
	}
	// The app was recreated after the template was saved, so it is not the same source.
	if got, err = cur.GetCustomTemplate(ctx, "custom-reborn"); err != nil || got.TeamID != "" || got.SourceProjectID != "" {
		t.Fatalf("recreated app row = %+v, %v", got, err)
	}
	next := newTestCustomTemplate()
	next.TeamID, next.SourceProjectID = "org_a", "proj_a"
	if err := cur.SaveCustomTemplate(ctx, next); err != nil {
		t.Fatal(err)
	}
	if got, err = cur.GetCustomTemplate(ctx, next.ID); err != nil || got.TeamID != "org_a" || got.SourceProjectID != "proj_a" {
		t.Fatalf("new row = %+v, %v", got, err)
	}
}

// A failing backfill must not stop startup, and a repeat run changes nothing.
func TestCustomTemplate_BackfillNeverBlocksOpen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO organizations (id, name, created_at) VALUES ('org_y', 'y', 'now')`,
		`INSERT INTO projects (id, name, created_at, org_id) VALUES ('proj_y', 'py', 'now', 'org_y')`,
		`INSERT INTO apps (id, name, project_id, created_at, updated_at) VALUES ('web', 'web', 'proj_y', '2026-01-01T00:00:00Z', 'now')`,
		`INSERT INTO desired_services (name, image, port, project_id, app_id, updated_at) VALUES ('web', 'nginx:1', 80, 'proj_y', 'web', 'now')`,
		`INSERT INTO custom_templates (id, name, compose, source_app, created_at, updated_at) VALUES ('custom-web', 'Web', 'services: {}', 'web', '2026-02-01T00:00:00Z', 'now')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if n, err := db.backfillCustomTemplateTeams(ctx); err != nil || n != 1 {
		t.Fatalf("first backfill = %d, %v", n, err)
	}
	if n, err := db.backfillCustomTemplateTeams(ctx); err != nil || n != 0 {
		t.Fatalf("second backfill = %d, %v, want a no op", n, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE custom_templates SET team_id = NULL`); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`PRAGMA foreign_keys = OFF`, `DROP TABLE apps`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	_ = db.Close()
	again, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("a backfill error must not fail Open: %v", err)
	}
	_ = again.Close()
}
