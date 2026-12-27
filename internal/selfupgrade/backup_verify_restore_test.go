package selfupgrade_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/rollback"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
)

// A restore edits its copy on purpose (stale jobs, links), so the check must accept that.
func TestVerifyBackupAcceptsRealRestore(t *testing.T) {
	ctx := context.Background()
	// edited counts the rows the restore is expected to have changed in its copy.
	for name, tc := range map[string]struct{ seed, edited string }{
		"empty": {},
		"tailscale cleanup": {
			`INSERT OR REPLACE INTO tailscale_settings (id, cleanup) VALUES (1, 1)`,
			`SELECT COUNT(*) FROM tailscale_settings WHERE cleanup = 0`,
		},
		"pending teardown": {
			`INSERT INTO pending_teardowns (name, created_at) VALUES ('a', '2020-01-01T00:00:00Z')`,
			`SELECT 1 - COUNT(*) FROM pending_teardowns`,
		},
		"node move": {
			`INSERT INTO node_moves (id, kind, resource, from_node_id, to_node_id, phase, status, started_at, updated_at)
				VALUES ('m1', 'app', 'a', 'n1', 'n2', 'copy', 'running', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z')`,
			`SELECT COUNT(*) FROM node_moves WHERE status = 'failed'`,
		},
		"preview environment": {
			`INSERT INTO preview_environments (id, app_name, pr_number, preview_app_id, branch, head_sha, status, created_at, updated_at)
				VALUES ('p1', 'a', 1, 'a-pr-1', 'b', 'abc', 'running', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z')`,
			`SELECT COUNT(*) FROM preview_environments WHERE updated_at > '2021'`,
		},
		"branch deploy": {
			`INSERT INTO branch_deploys (id, app_name, branch, slug, deploy_app_id, status, created_at, updated_at)
				VALUES ('b1', 'a', 'dev', 'dev', 'a-dev', 'running', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z')`,
			`SELECT COUNT(*) FROM branch_deploys WHERE updated_at > '2021'`,
		},
		"app expiry": {
			`INSERT INTO app_expiry (app_name, expires_at, set_at, stopped_at)
				VALUES ('a', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z', '2020-01-02T00:00:00Z')`,
			`SELECT COUNT(*) FROM app_expiry WHERE kept_reason != ''`,
		},
		"link": {
			`INSERT INTO links (id, name, role, state, created_at, updated_at) VALUES ('l1', 'l', 'dial', 'active', 1, 1)`,
			`SELECT COUNT(*) FROM links WHERE state = 'suspended'`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "backup.db")
			db, err := store.Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.seed != "" {
				raw, err := sql.Open("sqlite", "file:"+path)
				if err != nil {
					t.Fatal(err)
				}
				_, err = raw.ExecContext(ctx, tc.seed)
				_ = raw.Close()
				if err != nil {
					t.Fatalf("seed: %v", err)
				}
			}
			report, err := selfupgrade.VerifyBackup(ctx, selfupgrade.BackupVerifyOptions{
				Snapshot: path, ScratchBase: dir,
				Restore: func(scratch, snap string) (string, error) { return rollback.SwapInBackup(scratch, snap, time.Now()) },
			})
			if err != nil {
				t.Fatalf("verify: %v (%s)", err, report)
			}
			if tc.edited == "" {
				return
			}
			// Proves the seed is a row the restore really edits, so the case above is not vacuous.
			copied := filepath.Join(dir, "edited.db")
			if err := store.StageRestored(ctx, path, copied, time.Now()); err != nil {
				t.Fatal(err)
			}
			raw, err := sql.Open("sqlite", "file:"+copied)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = raw.Close() }()
			var n int
			if err := raw.QueryRowContext(ctx, tc.edited).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("restore edited %d rows, want 1", n)
			}
		})
	}
}
