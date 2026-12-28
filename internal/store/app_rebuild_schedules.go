package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AppRebuildSchedule is one app's recurring rebuild without cache.
type AppRebuildSchedule struct {
	AppName    string
	Cron       string
	Timezone   string
	NextFireAt time.Time
	LastFired  time.Time
	LastResult string
}

const rebuildScheduleColumns = `app_name, cron, timezone, next_fire_at, last_fired_at, last_result`

func scanRebuildSchedule(row interface{ Scan(...any) error }) (AppRebuildSchedule, error) {
	// ref: b2254287cd93
	var s AppRebuildSchedule
	var next, last string
	if err := row.Scan(&s.AppName, &s.Cron, &s.Timezone, &next, &last, &s.LastResult); err != nil {
		return s, err
	}
	s.NextFireAt, _ = time.Parse(time.RFC3339, next)
	s.LastFired, _ = time.Parse(time.RFC3339, last)
	return s, nil
}

func rebuildTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// GetAppRebuildSchedule returns found=false when the app has none.
func (db *DB) GetAppRebuildSchedule(ctx context.Context, app string) (AppRebuildSchedule, bool, error) {
	s, err := scanRebuildSchedule(db.QueryRowContext(ctx, `SELECT `+rebuildScheduleColumns+` FROM app_rebuild_schedules WHERE app_name = ?`, app))
	if errors.Is(err, sql.ErrNoRows) {
		return AppRebuildSchedule{}, false, nil
	}
	if err != nil {
		return AppRebuildSchedule{}, false, fmt.Errorf("store: get rebuild schedule: %w", err)
	}
	return s, true, nil
}

// SaveAppRebuildSchedule creates or replaces an app's schedule.
func (db *DB) SaveAppRebuildSchedule(ctx context.Context, s AppRebuildSchedule) error {
	_, err := db.ExecContext(ctx, `INSERT INTO app_rebuild_schedules (`+rebuildScheduleColumns+`) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET cron = excluded.cron, timezone = excluded.timezone, next_fire_at = excluded.next_fire_at,
		last_fired_at = excluded.last_fired_at, last_result = excluded.last_result`,
		s.AppName, s.Cron, s.Timezone, rebuildTime(s.NextFireAt), rebuildTime(s.LastFired), s.LastResult)
	if err != nil {
		return fmt.Errorf("store: save rebuild schedule: %w", err)
	}
	return nil
}

// ArmAppRebuildSchedule moves s to its next run. It returns false when the schedule was edited,
// removed or armed since s was read, and then changes nothing.
func (db *DB) ArmAppRebuildSchedule(ctx context.Context, s AppRebuildSchedule, next time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE app_rebuild_schedules SET next_fire_at = ?
		WHERE app_name = ? AND cron = ? AND timezone = ? AND next_fire_at = ?`,
		rebuildTime(next), s.AppName, s.Cron, s.Timezone, rebuildTime(s.NextFireAt))
	if err != nil {
		return false, fmt.Errorf("store: arm rebuild schedule: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: arm rebuild schedule: %w", err)
	}
	return n == 1, nil
}

// RecordAppRebuildResult notes how a run ended. It never brings back a schedule removed meanwhile.
func (db *DB) RecordAppRebuildResult(ctx context.Context, app string, fired time.Time, result string) error {
	if _, err := db.ExecContext(ctx, `UPDATE app_rebuild_schedules SET last_fired_at = ?, last_result = ? WHERE app_name = ?`,
		rebuildTime(fired), result, app); err != nil {
		return fmt.Errorf("store: record rebuild result: %w", err)
	}
	return nil
}

// DeleteAppRebuildSchedule removes an app's schedule.
func (db *DB) DeleteAppRebuildSchedule(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_rebuild_schedules WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete rebuild schedule: %w", err)
	}
	return nil
}

// ListAppRebuildSchedules returns every schedule.
func (db *DB) ListAppRebuildSchedules(ctx context.Context) ([]AppRebuildSchedule, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+rebuildScheduleColumns+` FROM app_rebuild_schedules ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list rebuild schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppRebuildSchedule
	for rows.Next() {
		s, err := scanRebuildSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan rebuild schedule: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
