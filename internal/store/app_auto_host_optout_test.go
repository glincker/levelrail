package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAppAutoHostOptOutRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	if off, err := db.GetAppAutoHostOptOut(ctx, "web"); err != nil || off {
		t.Fatalf("default = %v, %v, want not opted out", off, err)
	}
	if err := db.SetAppAutoHostOptOut(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppAutoHostOptOut(ctx, "web", true); err != nil {
		t.Fatalf("repeat set: %v", err)
	}
	m, err := db.ListAppAutoHostOptOuts(ctx)
	if err != nil || !m["web"] || len(m) != 1 {
		t.Fatalf("list = %v, %v", m, err)
	}
	if err := db.SetAppAutoHostOptOut(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	if off, _ := db.GetAppAutoHostOptOut(ctx, "web"); off {
		t.Fatal("opt-out not cleared")
	}
}

func TestMigration4491_ExistingDomainAppsKeepOnlyTheirDomains(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(4490))
	if err != nil {
		t.Fatalf("open at 4490: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO desired_services (name, image, port, domains, updated_at) VALUES ('owned', 'i:1', 80, '["a.example.com"]', '2026-12-01T00:00:00.000Z')`,
		`INSERT INTO desired_services (name, image, port, domains, updated_at) VALUES ('env', 'i:1', 80, '[]', '2026-12-01T00:00:00.000Z')`,
		`INSERT INTO desired_services (name, image, port, domains, updated_at) VALUES ('bare', 'i:1', 80, '[]', '2026-12-01T00:00:00.000Z')`,
		`INSERT INTO service_environment_domains (service_name, environment_id, domain) SELECT 'env', id, 'b.example.com' FROM environments LIMIT 1`,
		`INSERT INTO recently_deleted (kind, name, snapshot, last_backup, deleted_by, deleted_at) VALUES ('app', 'undoable', '{}', '', '', '2026-12-01T00:00:00Z')`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = db.Close() }()
	off, err := db.ListAppAutoHostBesideOff(ctx)
	if err != nil || len(off) != 3 || !off["owned"] || !off["env"] || !off["undoable"] {
		t.Fatalf("after upgrade = %v, %v; want owned, env and undoable", off, err)
	}

	if err := db.SaveDesiredService(ctx, DesiredService{Name: "later", Image: "i:1", Port: 80, Domains: []string{"c.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppAutoHostOptOut(ctx, "owned", false); err != nil {
		t.Fatal(err)
	}
	if off, err = db.ListAppAutoHostBesideOff(ctx); err != nil || off["later"] || off["owned"] || !off["env"] {
		t.Fatalf("after a new domain and turning one on = %v, %v; want only env and undoable", off, err)
	}
}
