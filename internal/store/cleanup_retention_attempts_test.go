package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

var attemptRowSeeds = map[string]string{ //nolint:gosec // G101: table names and SQL, no credentials
	"deploy_notes":          `INSERT INTO deploy_notes (deploy_attempt_id, service_name, note, updated_by, updated_at) VALUES (?1, 'web', 'n', 'u', ?2)`,
	"probe_attempts":        `INSERT INTO probe_attempts (deploy_attempt_id, target, success, probed_at) VALUES (?1, 't', 1, ?2)`,
	"deploy_supply_chain":   `INSERT INTO deploy_supply_chain (attempt_id, app_name, generated_at) VALUES (?1, 'web', ?2)`,
	"supply_chain_packages": `INSERT INTO supply_chain_packages (attempt_id, name_key, name, version) VALUES (?1, 'p', 'p', ?2)`,
	"supply_chain_findings": `INSERT INTO supply_chain_findings (attempt_id, vuln_key, vuln_id, version) VALUES (?1, 'v', 'v', ?2)`,
	"supply_chain_index":    `INSERT INTO supply_chain_index (attempt_id, app_name, indexed_at) VALUES (?1, 'web', ?2)`,
	"secret_scan_runs":      `INSERT INTO secret_scan_runs (attempt_id, app_name, policy, action, status, scanned_at) VALUES (?1, 'web', 'p', 'a', 's', ?2)`,
	"deploy_urls":           `INSERT INTO deploy_urls (service_name, app_name, attempt_id, host, created_at) VALUES ('web-' || ?1, 'web', ?1, 'h', ?2)`,
	"deploy_gate_events":    `INSERT INTO deploy_gate_events (deploy_attempt_id, service_name, phase, status, at) VALUES (?1, 'web', 'p', 's', ?2)`,
	"deploy_smoke_runs":     `INSERT INTO deploy_smoke_runs (deploy_attempt_id, trigger_kind, service_name, status, finished_at) VALUES (?1, 'auto', 'web', 'passed', ?2)`,
	"deploy_exit_captures":  `INSERT INTO deploy_exit_captures (service_name, attempt_id, image, container, exit_code, reason, message, captured_at) VALUES ('web', ?1, 'i', 'c', 1, 'r', 'm', ?2)`,
	"deploy_trace_steps":    `INSERT INTO deploy_trace_steps (attempt_id, step_key, step, status, started_at) VALUES (?1, 'k', 's', 'ok', ?2)`,
	"deploy_timelines":      `INSERT INTO deploy_timelines (attempt_id, service_name, payload, frozen_at) VALUES (?1, 'web', '{}', ?2)`,
}

// assertAttestationKept checks the signed attestation of id outlived whatever removed its attempt.
func assertAttestationKept(t *testing.T, db *DB, id string) {
	t.Helper()
	if _, err := db.GetBuildAttestation(context.Background(), id); err != nil {
		t.Errorf("attestation of %s: %v, want kept", id, err)
	}
}

func seedAttestation(t *testing.T, db *DB, id string, at time.Time) {
	t.Helper()
	a := BuildAttestation{AttemptID: id, App: "web", ImageDigest: "d", KeyID: "k", Envelope: "e", CreatedAt: at}
	if err := db.SaveBuildAttestation(context.Background(), a); err != nil {
		t.Fatalf("seed attestation for %s: %v", id, err)
	}
}

func seedAttemptRows(t *testing.T, db *DB, id string, at time.Time) {
	t.Helper()
	for _, d := range attemptDependents {
		if d.table == "deploy_pins" || d.table == "deploy_attempts" {
			continue
		}
		q, ok := attemptRowSeeds[d.table]
		if !ok {
			t.Fatalf("no seed for dependent table %s", d.table)
		}
		if _, err := db.ExecContext(context.Background(), q, id, at.UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatalf("seed %s for %s: %v", d.table, id, err)
		}
	}
}

// assertAttemptRows checks every seeded table holds the row for id, or none; kept names tables that must still hold it.
func assertAttemptRows(t *testing.T, db *DB, id string, present bool, kept ...string) {
	t.Helper()
	for table := range attemptRowSeeds {
		column := ""
		for _, d := range attemptDependents {
			if d.table == table {
				column = d.column
			}
		}
		var n int
		if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table+" WHERE "+column+" = ?", id).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		want := 0
		if present || strings.Contains(" "+strings.Join(kept, " ")+" ", " "+table+" ") {
			want = 1
		}
		if n != want {
			t.Errorf("%s rows for %s = %d, want %d", table, id, n, want)
		}
	}
}

func TestRetentionDeployAttemptsRemovesDependents(t *testing.T) {
	const day = 24 * time.Hour
	now := time.Now().UTC()
	cutoff := now.Add(-30 * day)

	tests := []struct {
		name string
		run  func(context.Context, *DB) (int64, error)
	}{
		{"by age", func(ctx context.Context, db *DB) (int64, error) {
			return db.RetentionDeleteOlder(ctx, RetentionDeployAttempts, cutoff, 1)
		}},
		{"by count", func(ctx context.Context, db *DB) (int64, error) {
			return db.RetentionDeleteOverCap(ctx, RetentionDeployAttempts, now.Add(-90*day), 1, 1)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			add := func(id, status string, age time.Duration) {
				t.Helper()
				a := DeployAttempt{ID: id, ServiceName: "web", Image: "web:" + id, Source: DeployAttemptSourceImage, Status: status, StartedAt: now.Add(-age)}
				if err := db.SaveDeployAttempt(ctx, a); err != nil {
					t.Fatalf("save %s: %v", id, err)
				}
				seedAttemptRows(t, db, id, now.Add(-age))
				seedAttestation(t, db, id, now.Add(-age))
			}
			add("gone-a", DeployAttemptStatusFailed, 60*day)
			add("gone-b", DeployAttemptStatusFailed, 59*day)
			add("pinned", DeployAttemptStatusFailed, 58*day)
			add("current", DeployAttemptStatusSucceeded, 57*day)
			add("recent", DeployAttemptStatusFailed, 40*day)
			if tt.name == "by age" {
				// Move it inside the window so only the two old failures expire.
				if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET started_at = ? WHERE id = 'recent'`, now.Format(time.RFC3339Nano)); err != nil {
					t.Fatalf("move recent: %v", err)
				}
			}
			if err := db.PinDeploy(ctx, "web", "pinned", "me"); err != nil {
				t.Fatalf("pin: %v", err)
			}

			n, err := tt.run(ctx, db)
			if err != nil || n != 2 {
				t.Fatalf("delete = %d, %v, want 2", n, err)
			}
			for _, id := range []string{"gone-a", "gone-b"} {
				assertAttemptRows(t, db, id, false, deployURLsTable)
				assertAttestationKept(t, db, id)
			}
			for _, id := range []string{"pinned", "current", "recent"} {
				assertAttemptRows(t, db, id, true)
			}
			// The janitor and app delete share this path.
			if err := db.DeleteDeployAttempts(ctx, []string{"recent"}); err != nil {
				t.Fatalf("delete recent: %v", err)
			}
			assertAttestationKept(t, db, "recent")
		})
	}
}

func TestRetentionSweepsOrphanedAttemptRows(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	// Probe rows reference their attempt, so they cannot be orphaned.
	probeSeed := attemptRowSeeds["probe_attempts"]
	delete(attemptRowSeeds, "probe_attempts")
	t.Cleanup(func() { attemptRowSeeds["probe_attempts"] = probeSeed })

	seed := func(id string, at time.Time) {
		t.Helper()
		for table, q := range attemptRowSeeds {
			if _, err := db.ExecContext(ctx, q, id, at.Format(time.RFC3339Nano)); err != nil {
				t.Fatalf("seed %s for %s: %v", table, id, err)
			}
		}
	}
	seed("orphan-old", now.Add(-60*24*time.Hour))
	seed("orphan-new", now)
	seedAttestation(t, db, "orphan-old", now.Add(-60*24*time.Hour))

	if _, err := db.RetentionDeleteOlder(ctx, RetentionDeployAttempts, now.Add(-30*24*time.Hour), 0); err != nil {
		t.Fatalf("delete: %v", err)
	}
	assertAttemptRows(t, db, "orphan-old", false, deployURLsTable)
	assertAttemptRows(t, db, "orphan-new", true)
	assertAttestationKept(t, db, "orphan-old")
}

// Which log branch a restore follows is read from these rows, so they last as long as a base backup they matter for.
func TestRetentionKeepsRestoresThatDecideTheTimeline(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	target := seedBackupTarget(t, db)
	seedSucceeded(t, db, target.ID, "b1", "2026-01-10T00:00:00Z")
	for _, r := range []struct{ id, database, day, status, note, fork, held string }{
		{"after the backup", "mydb", "11", BackupStatusSucceeded, "", "", ""},
		{"promoted but failed", "mydb", "12", BackupStatusFailed, "restart", PITRForkKept, ""},
		{"rolled back", "mydb", "05", BackupStatusFailed, "boom", PITRForkUndone, ""},
		{"not settled", "gone", "05", BackupStatusFailed, "restart", PITRForkOpen, ""},
		{"held", "gone", "05", BackupStatusFailed, "restart", "", "vol"},
		{"x before the backup", "mydb", "05", BackupStatusSucceeded, "", "", ""},
		{"x clone", "mydb", "11", BackupStatusSucceeded, PITRCloneNotePrefix + "copy", "", ""},
		{"x plain failure", "mydb", "11", BackupStatusFailed, "boom", "", ""},
		{"x no backup left", "gone", "11", BackupStatusSucceeded, "", "", ""},
		{"x rolled back, no backup left", "gone", "11", BackupStatusFailed, "boom", PITRForkUndone, ""},
	} {
		at := "2026-01-" + r.day + "T00:00:00Z"
		if _, err := db.ExecContext(ctx, `INSERT INTO pitr_restore_history
			(id, database_name, base_backup_history_id, target_timestamp, status, error, started_at, finished_at, fork_state, forked_at, held_volume)
			VALUES (?1, ?2, 'b1', ?3, ?4, ?5, ?3, ?3, ?6, CASE WHEN ?6 = '' THEN '' ELSE ?3 END, ?7)`,
			r.id, r.database, at, r.status, r.note, r.fork, r.held); err != nil {
			t.Fatal(err)
		}
	}
	cutoff := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if n, err := db.RetentionCountOlder(ctx, RetentionPITRRestore, cutoff); err != nil || n != 5 {
		t.Errorf("count = %d, %v, want 5", n, err)
	}
	if n, err := db.RetentionDeleteOlder(ctx, RetentionPITRRestore, cutoff, 100); err != nil || n != 5 {
		t.Errorf("deleted = %d, %v, want 5", n, err)
	}
	var left string
	if err := db.QueryRowContext(ctx, `SELECT group_concat(id, ', ') FROM (SELECT id FROM pitr_restore_history ORDER BY id)`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if want := "after the backup, held, not settled, promoted but failed, rolled back"; left != want {
		t.Errorf("kept %q, want %q", left, want)
	}
}
