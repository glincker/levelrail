package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// StatementCounter is the cumulative count and time of one statement.
type StatementCounter struct {
	ID      string  `json:"id"`
	Calls   int64   `json:"calls"`
	TotalMS float64 `json:"total_ms"`
	Query   string  `json:"query"`
}

// StatementSnapshot is what a database had counted when a deploy started. Reason is set when nothing could be read.
type StatementSnapshot struct {
	DeployID   string
	App        string
	Database   string
	CapturedAt string
	Reason     string
	StatsReset string
	Truncated  bool
	Statements []StatementCounter
}

const statementSnapshotColumns = `deploy_attempt_id, app_name, database_name, captured_at, reason, stats_reset, truncated, statements`

// SaveStatementSnapshot keeps the first snapshot of a deploy and database, and the keep newest per app and database.
func (db *DB) SaveStatementSnapshot(ctx context.Context, s StatementSnapshot, keep int) error {
	// ref: bdd159ac7c2f
	body, err := json.Marshal(s.Statements)
	if err != nil {
		return fmt.Errorf("store: encode statement snapshot: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO statement_snapshots (`+statementSnapshotColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.DeployID, s.App, s.Database, s.CapturedAt, s.Reason, s.StatsReset, s.Truncated, string(body)); err != nil {
		return fmt.Errorf("store: save statement snapshot: %w", err)
	}
	if keep > 0 {
		if _, err := db.ExecContext(ctx, `DELETE FROM statement_snapshots WHERE app_name = ?1 AND database_name = ?2 AND deploy_attempt_id IN (
			SELECT deploy_attempt_id FROM statement_snapshots WHERE app_name = ?1 AND database_name = ?2 ORDER BY captured_at DESC LIMIT -1 OFFSET ?3)`,
			s.App, s.Database, keep); err != nil {
			return fmt.Errorf("store: trim statement snapshots: %w", err)
		}
	}
	return nil
}

// GetStatementSnapshot returns the snapshot of one deploy, found false when none was taken.
func (db *DB) GetStatementSnapshot(ctx context.Context, deployID, database string) (StatementSnapshot, bool, error) {
	return scanStatementSnapshot(db.QueryRowContext(ctx, `SELECT `+statementSnapshotColumns+` FROM statement_snapshots WHERE deploy_attempt_id = ? AND database_name = ?`, deployID, database))
}

// NextStatementSnapshot returns the first readable snapshot of the app and database after at.
func (db *DB) NextStatementSnapshot(ctx context.Context, app, database, at string) (StatementSnapshot, bool, error) {
	return scanStatementSnapshot(db.QueryRowContext(ctx, `SELECT `+statementSnapshotColumns+` FROM statement_snapshots
		WHERE app_name = ? AND database_name = ? AND reason = '' AND captured_at > ? ORDER BY captured_at LIMIT 1`, app, database, at))
}

func scanStatementSnapshot(row *sql.Row) (StatementSnapshot, bool, error) {
	var s StatementSnapshot
	var body string
	err := row.Scan(&s.DeployID, &s.App, &s.Database, &s.CapturedAt, &s.Reason, &s.StatsReset, &s.Truncated, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return StatementSnapshot{}, false, nil
	}
	if err != nil {
		return StatementSnapshot{}, false, fmt.Errorf("store: read statement snapshot: %w", err)
	}
	if err := json.Unmarshal([]byte(body), &s.Statements); err != nil {
		return StatementSnapshot{}, false, fmt.Errorf("store: decode statement snapshot: %w", err)
	}
	return s, true, nil
}

// HasDeployAttemptSince reports whether any deploy started at or after since, so an idle server does no other work.
func (db *DB) HasDeployAttemptSince(ctx context.Context, since time.Time) (bool, error) {
	var newest sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT started_at FROM deploy_attempts ORDER BY started_at DESC, id DESC LIMIT 1`).Scan(&newest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("store: newest deploy start: %w", err)
	}
	at, err := time.Parse(time.RFC3339Nano, newest.String)
	if err != nil {
		return false, fmt.Errorf("store: parse newest deploy start: %w", err)
	}
	return !at.Before(since), nil
}
