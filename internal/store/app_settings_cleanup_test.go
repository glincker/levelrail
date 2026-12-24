package store

import (
	"context"
	"testing"
	"time"
)

func TestAppSettingsGoOnlyWithTheirOwnApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	apps := []string{"web", "web-2", "Web"}
	tables := []string{"pipelines", "pipeline_sync", "split_tests", "environment_bindings", "app_login_gate", "app_publish_locks", "app_lan_open"}
	column := map[string]string{"environment_bindings": "app", "app_login_gate": "app", "app_publish_locks": "service_name"}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, a := range apps {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: a, Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SavePipeline(ctx, Pipeline{ID: "pl_" + a, AppName: a, Name: "ci", YAML: "x", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO pipeline_sync (app_name) VALUES (?)`, a)
		exec(`INSERT INTO split_tests (id, app_name, status, variants, cookie_name, cookie_ttl_secs, created_at, updated_at) VALUES (?, ?, 'running', '[]', 'c', 1, 'now', 'now')`, "st_"+a, a)
		exec(`INSERT INTO split_test_stats (test_id, variant_id, bucket) VALUES (?, 'v', 'b')`, "st_"+a)
		exec(`INSERT INTO environment_bindings (app, updated_at) VALUES (?, 'now')`, a)
		exec(`INSERT INTO app_login_gate (app, updated_at) VALUES (?, 'now')`, a)
		exec(`INSERT INTO app_publish_locks (service_name, locked_at) VALUES (?, 'now')`, a)
		exec(`INSERT INTO app_lan_open (app_name, opened_at, expires_at, bind_address, host_port) VALUES (?, 'now', 'now', '10.0.0.1', 80)`, a)
	}
	if _, err := db.SavePipeline(ctx, Pipeline{ID: "pl_shared", AppName: InstancePipelineOwner(), Name: "ci", YAML: "x", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	check := func(stage string, webGone bool) {
		t.Helper()
		for _, table := range tables {
			col := column[table]
			if col == "" {
				col = "app_name"
			}
			for _, a := range apps {
				want := 1
				if a == "web" && webGone && table != "app_lan_open" {
					want = 0
				}
				if got := count(`SELECT COUNT(*) FROM `+table+` WHERE `+col+` = ?`, a); got != want {
					t.Errorf("%s: %s rows of %q = %d, want %d", stage, table, a, got, want)
				}
			}
		}
	}
	if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedApp, Name: "web", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(WithKeptRevisions(ctx), "web"); err != nil {
		t.Fatal(err)
	}
	check("soft delete", false)
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	check("purge", true)
	if n := count(`SELECT COUNT(*) FROM split_test_stats`); n != 2 {
		t.Errorf("split test stats = %d, want 2", n)
	}
	if n := count(`SELECT COUNT(*) FROM pipelines WHERE id = 'pl_shared'`); n != 1 {
		t.Error("the instance pipeline went with the app")
	}
}
