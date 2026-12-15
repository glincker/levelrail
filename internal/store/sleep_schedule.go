package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// SleepSchedule is a stored sleep and wake schedule; times are RFC 3339 UTC.
type SleepSchedule struct {
	ID, Name, Timezone, SleepCron, WakeCron   string
	Apps, Databases                           []string
	Enabled                                   bool
	PrincipalType, PrincipalID                string
	CheckedAt, LastRunAt, LastResult, Created string
}

var (
	// ErrSleepScheduleNotFound means no schedule has that id.
	ErrSleepScheduleNotFound = errors.New("store: sleep schedule not found")
	// ErrSleepScheduleExists means this creator already has the name.
	ErrSleepScheduleExists = errors.New("store: a sleep schedule with this name exists")
)

const sleepScheduleColumns = `id, name, timezone, sleep_cron, wake_cron, apps, databases, enabled, principal_type, principal_id, checked_at, last_run_at, last_result, created_at`

// CreateSleepSchedule inserts s.
func (db *DB) CreateSleepSchedule(ctx context.Context, s SleepSchedule) error {
	// ref: 5e1d0a1a81ff
	apps, err := json.Marshal(s.Apps)
	if err != nil {
		return fmt.Errorf("store: encode schedule apps: %w", err)
	}
	dbs, err := json.Marshal(s.Databases)
	if err != nil {
		return fmt.Errorf("store: encode schedule databases: %w", err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO sleep_schedules (`+sleepScheduleColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?)`,
		s.ID, s.Name, s.Timezone, s.SleepCron, s.WakeCron, string(apps), string(dbs), s.Enabled, s.PrincipalType, s.PrincipalID, s.CheckedAt, s.Created)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrSleepScheduleExists
	}
	if err != nil {
		return fmt.Errorf("store: create sleep schedule %q: %w", s.Name, err)
	}
	return nil
}

// ListSleepSchedules returns every schedule ordered by name.
func (db *DB) ListSleepSchedules(ctx context.Context) ([]SleepSchedule, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+sleepScheduleColumns+` FROM sleep_schedules ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list sleep schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SleepSchedule
	for rows.Next() {
		var s SleepSchedule
		var apps, dbs string
		if err := rows.Scan(&s.ID, &s.Name, &s.Timezone, &s.SleepCron, &s.WakeCron, &apps, &dbs, &s.Enabled, &s.PrincipalType, &s.PrincipalID, &s.CheckedAt, &s.LastRunAt, &s.LastResult, &s.Created); err != nil {
			return nil, fmt.Errorf("store: scan sleep schedule: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(apps), &s.Apps), json.Unmarshal([]byte(dbs), &s.Databases)); err != nil {
			return nil, fmt.Errorf("store: decode sleep schedule %q: %w", s.ID, err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteSleepSchedule removes one schedule.
func (db *DB) DeleteSleepSchedule(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM sleep_schedules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete sleep schedule %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSleepScheduleNotFound
	}
	return nil
}

// ClaimSleepSchedule moves checked_at from prev to next; false means another run took it.
func (db *DB) ClaimSleepSchedule(ctx context.Context, id, prev, next string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE sleep_schedules SET checked_at = ? WHERE id = ? AND checked_at = ?`, next, id, prev)
	if err != nil {
		return false, fmt.Errorf("store: claim sleep schedule %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetSleepScheduleResult records the outcome of a run.
func (db *DB) SetSleepScheduleResult(ctx context.Context, id, at, result string) error {
	if _, err := db.ExecContext(ctx, `UPDATE sleep_schedules SET last_run_at = ?, last_result = ? WHERE id = ?`, at, result, id); err != nil {
		return fmt.Errorf("store: set sleep schedule result %q: %w", id, err)
	}
	return nil
}

// UpdateSleepSchedule rewrites the editable fields and the owner; run history stays.
func (db *DB) UpdateSleepSchedule(ctx context.Context, s SleepSchedule) error {
	apps, err := json.Marshal(s.Apps)
	if err != nil {
		return fmt.Errorf("store: encode schedule apps: %w", err)
	}
	dbs, err := json.Marshal(s.Databases)
	if err != nil {
		return fmt.Errorf("store: encode schedule databases: %w", err)
	}
	res, err := db.ExecContext(ctx, `UPDATE sleep_schedules SET name = ?, timezone = ?, sleep_cron = ?, wake_cron = ?, apps = ?, databases = ?, enabled = ?, principal_type = ?, principal_id = ?, checked_at = ? WHERE id = ?`,
		s.Name, s.Timezone, s.SleepCron, s.WakeCron, string(apps), string(dbs), s.Enabled, s.PrincipalType, s.PrincipalID, s.CheckedAt, s.ID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrSleepScheduleExists
	}
	if err != nil {
		return fmt.Errorf("store: update sleep schedule %q: %w", s.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSleepScheduleNotFound
	}
	return nil
}

// SetSleepScheduleEnabled pauses or resumes one schedule; a non-empty checkedAt also moves its check time.
func (db *DB) SetSleepScheduleEnabled(ctx context.Context, id string, enabled bool, checkedAt string) error {
	res, err := db.ExecContext(ctx, `UPDATE sleep_schedules SET enabled = ?, checked_at = CASE WHEN ? = '' THEN checked_at ELSE ? END WHERE id = ?`, enabled, checkedAt, checkedAt, id)
	if err != nil {
		return fmt.Errorf("store: set sleep schedule %q enabled: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSleepScheduleNotFound
	}
	return nil
}
