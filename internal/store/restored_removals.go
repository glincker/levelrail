package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// restoredMoveNote is what a move or drain that ran when the backup was taken says afterwards.
const restoredMoveNote = "ended by a restore from a backup: check where the app or database runs, start it if it is stopped, then move it again"

// restoredRemovals are the stored jobs that would delete something on their next run. In a restored
// database they are as old as the backup, and what they name can have been created again since.
var restoredRemovals = []struct {
	table, stmt string
	args        func(now time.Time) []any
}{
	{table: "pending_teardowns", stmt: `DELETE FROM pending_teardowns`},
	{table: "database_teardown_jobs", stmt: `DELETE FROM database_teardown_jobs`},
	{table: "spread_cleanup_nodes", stmt: `DELETE FROM spread_cleanup_nodes`},
	{table: "preview_pending_volumes", stmt: `DELETE FROM preview_pending_volumes`},
	// The undo entry stays, only its order to delete DNS records at the end is dropped.
	{table: "recently_deleted", stmt: `UPDATE recently_deleted SET snapshot = json_remove(snapshot, '$.undo.remove_dns', '$.Labels."remove-dns-on-expiry"')
		WHERE CASE WHEN json_valid(snapshot) THEN json_extract(snapshot, '$.undo.remove_dns') = 1
			OR json_extract(snapshot, '$.Labels."remove-dns-on-expiry"') = 'true' END`},
	// A resumed move past its deadline rolls back, which deletes the volumes on its target.
	{table: "node_moves", args: endedMoveArgs, stmt: `UPDATE node_moves SET status = 'failed', error = ?, updated_at = ?, finished_at = ? WHERE status = 'running'`},
	{table: "node_drains", args: endedMoveArgs, stmt: `UPDATE node_drains SET status = 'failed', error = ?, updated_at = ?, finished_at = ? WHERE status = 'running'`},
	{table: "plugins", stmt: `UPDATE plugins SET state = 'disabled' WHERE state = 'removing'`},
	{table: "tailscale_settings", stmt: `UPDATE tailscale_settings SET cleanup = 0 WHERE cleanup <> 0`},
	// An expiry that passed since the backup would delete on the first sweep, so its time starts again.
	{table: "sandboxes", stmt: `UPDATE sandboxes SET expires_at = ? + (expires_at - created_at) WHERE expires_at <= ?`,
		args: func(now time.Time) []any { return []any{now.Unix(), now.Unix()} }},
	// A started removal ends as failed. For a preview the reason alone also marks one, so it goes too.
	{table: "preview_environments", args: restoredAtArg, stmt: `UPDATE preview_environments SET updated_at = ?,
		status = CASE WHEN status = '` + PreviewStatusRemoving + `' THEN '` + PreviewStatusFailed + `' ELSE status END,
		status_reason = CASE WHEN status_reason LIKE 'teardown left %' THEN '' ELSE status_reason END`},
	{table: "branch_deploys", args: restoredAtArg, stmt: `UPDATE branch_deploys SET updated_at = ?,
		status = CASE WHEN status = '` + BranchDeployRemoving + `' THEN '` + BranchDeployFailed + `' ELSE status END`},
}

func restoredAtArg(now time.Time) []any { return []any{now.UTC().Format(time.RFC3339Nano)} }

func endedMoveArgs(now time.Time) []any {
	// ref: 7d5c6df60a23
	at := now.UTC().Format(time.RFC3339Nano)
	return []any{restoredMoveNote, at, at}
}

// StageRestored copies the backup at src to dst and clears what it would do on its first run, so only a finished
// copy is ever renamed over the live database. A failure leaves nothing at dst.
func StageRestored(ctx context.Context, src, dst string, now time.Time) (err error) {
	if err := StageCopy(src, dst); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, dropStaged(dst))
		}
	}()
	if err := KeepRestoredAppExpiries(ctx, dst); err != nil {
		return err
	}
	if err := ClearRestoredRemovals(ctx, dst, now); err != nil {
		return err
	}
	if _, err := SuspendRestoredLinks(ctx, dst); err != nil {
		return err
	}
	return syncRestored(dst)
}

// StageCopy copies the backup at src to dst unchanged and flushes it. A failure leaves nothing at dst.
func StageCopy(src, dst string) error {
	// A log an earlier, cut off attempt left beside dst would be replayed into this copy.
	if err := dropStaged(dst); err != nil {
		return fmt.Errorf("store: remove an earlier restored copy: %w", err)
	}
	in, err := os.Open(src) //nolint:gosec // caller validated the backup path
	if err != nil {
		return fmt.Errorf("store: open backup: %w", err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // operator-controlled data dir
	if err != nil {
		return fmt.Errorf("store: create restored copy: %w", err)
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return errors.Join(fmt.Errorf("store: copy backup: %w", err), dropStaged(dst))
	}
	return nil
}

func dropStaged(dst string) error {
	var errs []error
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(dst + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// syncRestored refuses a copy with changes still in its log, because only the database file itself is renamed.
func syncRestored(path string) error {
	if st, err := os.Stat(path + "-wal"); err == nil && st.Size() > 0 {
		return errors.New("store: restored copy was not written back completely")
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0o600) //nolint:gosec // operator-controlled data dir
	if err != nil {
		return fmt.Errorf("store: sync restored copy: %w", err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("store: sync restored copy: %w", err)
	}
	return nil
}

// RestoreEndedMove is a move between servers that a restore ended.
type RestoreEndedMove struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	FromNodeID string `json:"from_server_id"`
	ToNodeID   string `json:"to_server_id"`
	// Stopped means the app or database stays stopped until somebody starts it.
	Stopped bool `json:"stopped"`
}

// ListRestoreEndedMoves returns the ended moves of apps and databases that still exist and were not moved since.
func (db *DB) ListRestoreEndedMoves(ctx context.Context) ([]RestoreEndedMove, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT m.kind, m.resource, m.from_node_id, m.to_node_id, COALESCE(s.suspended, d.suspended, 0)
		FROM node_moves m
		LEFT JOIN desired_services s ON m.kind = 'app' AND s.name = m.resource
		LEFT JOIN desired_databases d ON m.kind = 'database' AND d.name = m.resource
		WHERE m.status = 'failed' AND m.error = ? AND COALESCE(s.name, d.name) IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM node_moves n WHERE n.kind = m.kind AND n.resource = m.resource AND n.rowid > m.rowid)
		ORDER BY m.resource, m.kind`, restoredMoveNote)
	if err != nil {
		return nil, fmt.Errorf("store: list moves ended by a restore: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RestoreEndedMove
	for rows.Next() {
		var m RestoreEndedMove
		if err := rows.Scan(&m.Kind, &m.Name, &m.FromNodeID, &m.ToNodeID, &m.Stopped); err != nil {
			return nil, fmt.Errorf("store: scan move ended by a restore: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ClearRestoredRemovals drops the removals an old database still owes, before it goes live. What
// they would have deleted shows up in the review after the restore instead.
func ClearRestoredRemovals(ctx context.Context, path string, now time.Time) error {
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return fmt.Errorf("store: open restored database: %w", err)
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: clear restored removals: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range restoredRemovals {
		var n int
		// A backup from an older release does not have every table.
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, r.table).Scan(&n); err != nil {
			return fmt.Errorf("store: inspect restored %s: %w", r.table, err)
		}
		if n == 0 {
			continue
		}
		var args []any
		if r.args != nil {
			args = r.args(now)
		}
		if _, err := tx.ExecContext(ctx, r.stmt, args...); err != nil {
			return fmt.Errorf("store: clear restored %s: %w", r.table, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: clear restored removals: %w", err)
	}
	return nil
}
