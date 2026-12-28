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

// The delete triggers, not appNameSettings, free these: a reused name must start with none.
func TestAppSettingsReusedNameStartsWithoutGrants(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	save := func() {
		t.Helper()
		if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	save()
	for _, q := range []string{
		`INSERT INTO app_device_grants (app, node_id, path, granted_by, created_at) VALUES ('web', 'n', '/dev/x', 'u', 'now')`,
		`INSERT INTO app_workload_identity (app, enabled, audiences, ttl_seconds, created_at, updated_at) VALUES ('web', 1, '[]', 60, 'now', 'now')`,
		`INSERT INTO app_guest_links (id, app, label, token_hash, created_by, created_at, expires_at) VALUES ('gl', 'web', 'l', 'h', 'u', 'now', 'later')`,
		`INSERT INTO app_guest_sessions (token_hash, link_id, domain, expires_at) VALUES ('s', 'gl', 'web.example.com', 'later')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.DeleteDesiredService(WithKeptRevisions(ctx), "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	save()
	for _, table := range []string{"app_device_grants", "app_workload_identity", "app_guest_links", "app_guest_sessions"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s rows = %d, want 0", table, n)
		}
	}
}

// A new app of a deleted app's name must not inherit its release automation.
func TestAppSettingsReleaseAutomationGoesWithApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployGate(ctx, DeployGate{AppName: "web", URL: "https://gate.example.com", TimeoutSeconds: 5, OnTimeout: "block"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveShippedComment(ctx, ShippedComment{AppName: "web"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppArchiveSource(ctx, AppArchiveSource{AppName: "web", Kind: ArchiveSourceURL}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"deploy_gates", "shipped_comments", "app_archive_sources"} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s rows = %d, want 0", table, n)
		}
	}
}

func TestAppDeleteLeavesReleaseGroupsAndConditions(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, a := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: a, Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	for name, apps := range map[string][]string{"both": {"web", "api"}, "solo": {"web"}} {
		if err := db.SaveReleaseGroup(ctx, ReleaseGroup{Name: name, Apps: apps}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveReleaseGroupRun(ctx, ReleaseGroupRun{ID: "r_" + name, Group: name, Status: "failed", Steps: "[]", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveConditionalPromotion(ctx, "sd_gone", time.Minute, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO scheduled_deploys (id, service_name, kind, status, run_at, created_at, updated_at) VALUES ('sd_gone', 'web', ?, ?, 'now', 'now', 'now')`, ScheduledDeployKindPromote, ScheduledDeployPending); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	groups, err := db.ListReleaseGroups(ctx)
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups = %v, %v", groups, err)
	}
	if got := groups[0].Apps; len(got) != 1 || got[0] != "api" {
		t.Errorf("both = %v, want [api]", got)
	}
	if got := groups[1].Apps; got == nil || len(got) != 0 {
		t.Errorf("solo = %#v, want empty", got)
	}
	for q, want := range map[string]int{
		`SELECT COUNT(*) FROM release_group_runs WHERE group_name = 'both'`: 1,
		`SELECT COUNT(*) FROM release_group_runs WHERE group_name = 'solo'`: 0,
		`SELECT COUNT(*) FROM conditional_promotions`:                       0,
	} {
		var n int
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
}

func TestArchiveResultNeverRestoresARemovedSource(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	src := AppArchiveSource{AppName: "web", Kind: ArchiveSourceURL, URL: "https://example.com/a.tgz"}
	if err := db.SaveAppArchiveSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	done := src
	done.LastVersion, done.CheckedAt = "v1", time.Now()
	if err := db.SaveAppArchiveResult(ctx, done); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetAppArchiveSource(ctx, "web"); err != nil || got == nil || got.LastVersion != "v1" {
		t.Fatalf("result = %+v, %v", got, err)
	}
	if err := db.DeleteAppArchiveSource(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppArchiveResult(ctx, done); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetAppArchiveSource(ctx, "web"); err != nil || got != nil {
		t.Fatalf("removed source came back: %+v, %v", got, err)
	}
}

func TestAppDeleteRemovesSecretRequests(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSecretRequest(ctx, SecretRequest{ID: "r", TokenHash: "h", App: "web", Fields: []string{"K"},
		OwnerType: "session", OwnerID: "u", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.PeekSecretRequest(ctx, "h", time.Now()); err == nil {
		t.Fatal("a link outlived its app")
	}
}

func TestDeletedAppNameFreesPlacementStatusAndMaintenance(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, name := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetPlacementSelector(ctx, NodeMoveKindApp, name, map[string]string{"gpu": "true"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveStatusComponent(ctx, StatusComponent{ID: "sc_" + name, Kind: "app", Target: name, DisplayName: name}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.InsertMaintenanceWindow(ctx, MaintenanceWindow{ID: "mw_" + name, Title: "t", Scope: MaintenanceScopeApp, Target: name, StartsAt: time.Now(), EndsAt: time.Now().Add(time.Hour), Freeze: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM placement_selectors WHERE resource = ?`,
		`SELECT COUNT(*) FROM status_components WHERE target = ?`,
		`SELECT COUNT(*) FROM maintenance_windows WHERE target = ?`,
	} {
		for name, want := range map[string]bool{"web": false, "api": true} {
			var got int
			if err := db.QueryRowContext(ctx, q, name).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if (got > 0) != want {
				t.Errorf("%s %q = %d, want rows: %v", q, name, got, want)
			}
		}
	}
}
