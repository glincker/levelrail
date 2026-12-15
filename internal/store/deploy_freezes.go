package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrDeployFreezeNotFound is returned when no named freeze has the given id.
var ErrDeployFreezeNotFound = errors.New("store: deploy freeze not found")

// Freeze kinds and scopes of a named deploy freeze.
const (
	FreezeKindOnce   = "once"
	FreezeKindWeekly = "weekly"
	FreezeScopeAll   = "all"
	FreezeScopeEnv   = "environment"
	FreezeScopeApps  = "apps"
)

// DeployFreeze is a named freeze: a one-off StartsAt..EndsAt range, or a weekly window that starts
// at StartTime on each of Weekdays (0 is Sunday) in Timezone and lasts DurationMinutes.
type DeployFreeze struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Kind            string    `json:"kind"`
	StartsAt        time.Time `json:"starts_at,omitzero"`
	EndsAt          time.Time `json:"ends_at,omitzero"`
	Weekdays        []int     `json:"weekdays"`
	StartTime       string    `json:"start_time,omitempty"`
	DurationMinutes int       `json:"duration_minutes,omitempty"`
	Timezone        string    `json:"timezone"`
	Scope           string    `json:"scope"`
	Environment     string    `json:"environment,omitempty"`
	Apps            []string  `json:"apps"`
	Reason          string    `json:"reason,omitempty"`
	Enabled         bool      `json:"enabled"`
	CreatedBy       string    `json:"created_by,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

const deployFreezeColumns = `id, name, kind, starts_at, ends_at, weekdays, start_time, duration_minutes, timezone, scope, environment, apps, reason, enabled, created_by, created_at, updated_at`

func scanDeployFreeze(scan func(...any) error) (DeployFreeze, error) {
	// ref: 7e99ff8421f4
	var f DeployFreeze
	var starts, ends, weekdays, apps, created, updated string
	if err := scan(&f.ID, &f.Name, &f.Kind, &starts, &ends, &weekdays, &f.StartTime, &f.DurationMinutes, &f.Timezone,
		&f.Scope, &f.Environment, &apps, &f.Reason, &f.Enabled, &f.CreatedBy, &created, &updated); err != nil {
		return f, err
	}
	if err := json.Unmarshal([]byte(weekdays), &f.Weekdays); err != nil {
		return f, fmt.Errorf("store: deploy freeze %q weekdays: %w", f.ID, err)
	}
	if err := json.Unmarshal([]byte(apps), &f.Apps); err != nil {
		return f, fmt.Errorf("store: deploy freeze %q apps: %w", f.ID, err)
	}
	f.StartsAt, _ = time.Parse(time.RFC3339Nano, starts)
	f.EndsAt, _ = time.Parse(time.RFC3339Nano, ends)
	f.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	f.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	if f.Weekdays == nil {
		f.Weekdays = []int{}
	}
	if f.Apps == nil {
		f.Apps = []string{}
	}
	return f, nil
}

func freezeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// ListDeployFreezes returns every named freeze by name.
func (db *DB) ListDeployFreezes(ctx context.Context) ([]DeployFreeze, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+deployFreezeColumns+` FROM deploy_freezes ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy freezes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployFreeze
	for rows.Next() {
		f, err := scanDeployFreeze(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetDeployFreeze returns one named freeze or ErrDeployFreezeNotFound.
func (db *DB) GetDeployFreeze(ctx context.Context, id string) (*DeployFreeze, error) {
	f, err := scanDeployFreeze(db.QueryRowContext(ctx, `SELECT `+deployFreezeColumns+` FROM deploy_freezes WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDeployFreezeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get deploy freeze %q: %w", id, err)
	}
	return &f, nil
}

// SaveDeployFreeze creates or replaces a named freeze.
func (db *DB) SaveDeployFreeze(ctx context.Context, f DeployFreeze) error {
	weekdays, err := json.Marshal(f.Weekdays)
	if err != nil {
		return err
	}
	apps, err := json.Marshal(f.Apps)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if f.CreatedAt.IsZero() {
		f.CreatedAt = now
	}
	_, err = db.ExecContext(ctx, `INSERT INTO deploy_freezes (`+deployFreezeColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, starts_at = excluded.starts_at,
			ends_at = excluded.ends_at, weekdays = excluded.weekdays, start_time = excluded.start_time,
			duration_minutes = excluded.duration_minutes, timezone = excluded.timezone, scope = excluded.scope,
			environment = excluded.environment, apps = excluded.apps, reason = excluded.reason,
			enabled = excluded.enabled, updated_at = excluded.updated_at`,
		f.ID, f.Name, f.Kind, freezeTime(f.StartsAt), freezeTime(f.EndsAt), string(weekdays), f.StartTime, f.DurationMinutes,
		f.Timezone, f.Scope, f.Environment, string(apps), f.Reason, f.Enabled, f.CreatedBy, freezeTime(f.CreatedAt), freezeTime(now))
	if err != nil {
		return fmt.Errorf("store: save deploy freeze %q: %w", f.ID, err)
	}
	return nil
}

// DeleteDeployFreeze removes one named freeze.
func (db *DB) DeleteDeployFreeze(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM deploy_freezes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete deploy freeze %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeployFreezeNotFound
	}
	return nil
}

// AppEnvironment returns the environment id and name of an app; both are empty when it has none.
func (db *DB) AppEnvironment(ctx context.Context, app string) (id, name string, err error) {
	err = db.QueryRowContext(ctx, `SELECT COALESCE(d.environment_id, ''), COALESCE(e.name, '')
		FROM desired_services d LEFT JOIN environments e ON e.id = d.environment_id WHERE d.name = ?`, app).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("store: app environment %q: %w", app, err)
	}
	return id, name, nil
}
