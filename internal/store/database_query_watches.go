package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrQueryWatchNotFound is returned when a saved query has no watch.
var ErrQueryWatchNotFound = errors.New("store: query watch not found")

// Watch states. Only firing raises an alert; error means the query could not be measured.
const (
	QueryWatchPending = "pending"
	QueryWatchOK      = "ok"
	QueryWatchFiring  = "firing"
	QueryWatchError   = "error"
)

// ErrQueryWatchLimit is returned when a database already holds its most watches.
var ErrQueryWatchLimit = errors.New("store: database has the most query watches it may have")

// DatabaseQueryWatch schedules one saved query and holds its last verdict (migrations/3453).
type DatabaseQueryWatch struct {
	ID            string
	DatabaseName  string
	SavedQueryID  string
	PrincipalType string
	PrincipalID   string
	Interval      time.Duration
	Comparator    string
	Threshold     float64
	Enabled       bool
	// SettingsVersion counts saves of the watch settings; a run result only applies to the version it measured.
	SettingsVersion int64
	State           string
	LastValue       *float64
	PrevValue       *float64
	LastError       string
	LastRunAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

const queryWatchCols = `id, database_name, saved_query_id, principal_type, principal_id, interval_seconds, comparator, threshold, enabled, settings_version, state, last_value, prev_value, last_error, last_run_at, created_at, updated_at`

func scanQueryWatch(row interface{ Scan(...any) error }) (DatabaseQueryWatch, error) {
	// ref: 434dee1698d6
	var w DatabaseQueryWatch
	var secs, enabled int
	var last, prev sql.NullFloat64
	var ran, created, updated string
	if err := row.Scan(&w.ID, &w.DatabaseName, &w.SavedQueryID, &w.PrincipalType, &w.PrincipalID, &secs, &w.Comparator, &w.Threshold, &enabled, &w.SettingsVersion, &w.State, &last, &prev, &w.LastError, &ran, &created, &updated); err != nil {
		return DatabaseQueryWatch{}, err
	}
	w.Interval = time.Duration(secs) * time.Second
	w.Enabled = enabled == 1
	if last.Valid {
		w.LastValue = &last.Float64
	}
	if prev.Valid {
		w.PrevValue = &prev.Float64
	}
	w.LastRunAt, _ = time.Parse(time.RFC3339Nano, ran)
	w.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	w.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return w, nil
}

// GetDatabaseSavedQueryByID loads a saved query by id for the watch runner, which acts for the watch owner.
func (db *DB) GetDatabaseSavedQueryByID(ctx context.Context, database, id string) (DatabaseSavedQuery, error) {
	var q DatabaseSavedQuery
	var created, updated string
	err := db.QueryRowContext(ctx, `
		SELECT id, database_name, principal_type, principal_id, name, sql_text, created_at, updated_at
		FROM database_saved_queries WHERE id = ? AND database_name = ?
	`, id, database).Scan(&q.ID, &q.DatabaseName, &q.PrincipalType, &q.PrincipalID, &q.Name, &q.SQL, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseSavedQuery{}, ErrSavedQueryNotFound
	}
	if err != nil {
		return DatabaseSavedQuery{}, fmt.Errorf("store: load saved query %q: %w", id, err)
	}
	q.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	q.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return q, nil
}

// SaveDatabaseQueryWatch creates or replaces the watch of a saved query and resets its verdict.
// The database check, the per database cap (maxPerDB, 0 means no cap) and the write share one transaction
// with database deletion, so a watch cannot outlive its database or push past the cap.
func (db *DB) SaveDatabaseQueryWatch(ctx context.Context, w DatabaseQueryWatch, maxPerDB int) (DatabaseQueryWatch, error) {
	id, err := newQueryID("qw_")
	if err != nil {
		return DatabaseQueryWatch{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	enabled := 0
	if w.Enabled {
		enabled = 1
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: begin: %w", w.SavedQueryID, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The no-op write takes the write lock first, so the checks below cannot interleave with a delete.
	if _, err := tx.ExecContext(ctx, `UPDATE desired_databases SET name = name WHERE name = ?`, w.DatabaseName); err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: lock database: %w", w.SavedQueryID, err)
	}
	var one int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM desired_databases WHERE name = ?`, w.DatabaseName).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return DatabaseQueryWatch{}, ErrDatabaseNotFound
	} else if err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: check database: %w", w.SavedQueryID, err)
	}
	if maxPerDB > 0 {
		var replacing, count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(saved_query_id = ?), 0) FROM database_query_watches WHERE database_name = ?`, w.SavedQueryID, w.DatabaseName).Scan(&count, &replacing); err != nil {
			return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: count: %w", w.SavedQueryID, err)
		}
		if replacing == 0 && count >= maxPerDB {
			return DatabaseQueryWatch{}, ErrQueryWatchLimit
		}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO database_query_watches (id, database_name, saved_query_id, principal_type, principal_id, interval_seconds, comparator, threshold, enabled, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)
		ON CONFLICT (saved_query_id) DO UPDATE SET interval_seconds = excluded.interval_seconds, comparator = excluded.comparator,
			threshold = excluded.threshold, enabled = excluded.enabled, state = 'pending', last_value = NULL, prev_value = NULL,
			last_error = '', last_run_at = '', updated_at = excluded.updated_at, settings_version = settings_version + 1
	`, id, w.DatabaseName, w.SavedQueryID, w.PrincipalType, w.PrincipalID, int(w.Interval/time.Second), w.Comparator, w.Threshold, enabled, now, now)
	if err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: %w", w.SavedQueryID, err)
	}
	if err := tx.Commit(); err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: save query watch for %q: commit: %w", w.SavedQueryID, err)
	}
	return db.GetDatabaseQueryWatch(ctx, w.SavedQueryID)
}

// GetDatabaseQueryWatch returns the watch of one saved query.
func (db *DB) GetDatabaseQueryWatch(ctx context.Context, savedQueryID string) (DatabaseQueryWatch, error) {
	w, err := scanQueryWatch(db.QueryRowContext(ctx, `SELECT `+queryWatchCols+` FROM database_query_watches WHERE saved_query_id = ?`, savedQueryID))
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseQueryWatch{}, ErrQueryWatchNotFound
	}
	if err != nil {
		return DatabaseQueryWatch{}, fmt.Errorf("store: load query watch %q: %w", savedQueryID, err)
	}
	return w, nil
}

// ListDatabaseQueryWatches returns the watches of one database, or of every database when database is empty.
func (db *DB) ListDatabaseQueryWatches(ctx context.Context, database string) ([]DatabaseQueryWatch, error) {
	q := `SELECT ` + queryWatchCols + ` FROM database_query_watches`
	args := []any{}
	if database != "" {
		q += ` WHERE database_name = ?`
		args = append(args, database)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY last_run_at, created_at`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list query watches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseQueryWatch{}
	for rows.Next() {
		w, err := scanQueryWatch(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan query watch: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// RecordDatabaseQueryWatchRun stores one run's verdict and rotates the last value into prev for the changes condition.
// A run measured under an older settings version is dropped and reported as applied=false.
func (db *DB) RecordDatabaseQueryWatchRun(ctx context.Context, id string, version int64, state string, value *float64, runErr string, at time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE database_query_watches SET state = ?, prev_value = CASE WHEN ? IS NULL THEN prev_value ELSE last_value END,
			last_value = CASE WHEN ? IS NULL THEN last_value ELSE ? END, last_error = ?, last_run_at = ?
		WHERE id = ? AND settings_version = ?
	`, state, value, value, value, runErr, at.UTC().Format(time.RFC3339Nano), id, version)
	if err != nil {
		return false, fmt.Errorf("store: record query watch run %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteDatabaseQueryWatch removes the watch of a saved query owned by the given principal.
// An empty principalType and principalID matches any owner, for an administrator.
func (db *DB) DeleteDatabaseQueryWatch(ctx context.Context, database, savedQueryID, principalType, principalID string) error {
	q := `DELETE FROM database_query_watches WHERE saved_query_id = ? AND database_name = ?`
	args := []any{savedQueryID, database}
	if principalType != "" || principalID != "" {
		q += ` AND principal_type = ? AND principal_id = ?`
		args = append(args, principalType, principalID)
	}
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf("store: delete query watch %q: %w", savedQueryID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrQueryWatchNotFound
	}
	return nil
}

// CountDatabaseQueryWatches counts a database's watches, for the per database cap.
func (db *DB) CountDatabaseQueryWatches(ctx context.Context, database string) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_query_watches WHERE database_name = ?`, database).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count query watches: %w", err)
	}
	return n, nil
}
