package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ReleaseGroup is a set of apps that ship together, in deploy order.
type ReleaseGroup struct {
	Name                 string
	Apps                 []string
	HealthTimeoutSeconds int
}

// ReleaseGroupRun is one history row; Steps is the JSON list of per app results.
type ReleaseGroupRun struct {
	ID, Group, Status, Steps, Actor string
	CreatedAt, FinishedAt           time.Time
}

// SaveReleaseGroup inserts or replaces a group.
func (db *DB) SaveReleaseGroup(ctx context.Context, g ReleaseGroup) error {
	// ref: e7be18b1ed43
	apps, err := json.Marshal(g.Apps)
	if err != nil {
		return fmt.Errorf("store: marshal release group apps: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO release_groups (name, apps, health_timeout_seconds) VALUES (?,?,?)`,
		g.Name, string(apps), g.HealthTimeoutSeconds); err != nil {
		return fmt.Errorf("store: save release group: %w", err)
	}
	return nil
}

// ListReleaseGroups returns every group by name.
func (db *DB) ListReleaseGroups(ctx context.Context) ([]ReleaseGroup, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, apps, health_timeout_seconds FROM release_groups ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list release groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ReleaseGroup
	for rows.Next() {
		var g ReleaseGroup
		var apps string
		if err := rows.Scan(&g.Name, &apps, &g.HealthTimeoutSeconds); err != nil {
			return nil, fmt.Errorf("store: scan release group: %w", err)
		}
		if err := json.Unmarshal([]byte(apps), &g.Apps); err != nil {
			return nil, fmt.Errorf("store: decode release group apps: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeleteReleaseGroup removes a group and its history.
func (db *DB) DeleteReleaseGroup(ctx context.Context, name string) error {
	for _, q := range []string{`DELETE FROM release_groups WHERE name = ?`, `DELETE FROM release_group_runs WHERE group_name = ?`} {
		if _, err := db.ExecContext(ctx, q, name); err != nil {
			return fmt.Errorf("store: delete release group: %w", err)
		}
	}
	return nil
}

// SaveReleaseGroupRun inserts or updates a run.
func (db *DB) SaveReleaseGroupRun(ctx context.Context, r ReleaseGroupRun) error {
	finished := ""
	if !r.FinishedAt.IsZero() {
		finished = tsString(r.FinishedAt)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO release_group_runs (id, group_name, status, steps, actor, created_at, finished_at) VALUES (?,?,?,?,?,?,?)`,
		r.ID, r.Group, r.Status, r.Steps, r.Actor, tsString(r.CreatedAt), finished); err != nil {
		return fmt.Errorf("store: save release group run: %w", err)
	}
	return nil
}

const releaseGroupRunColumns = `id, group_name, status, steps, actor, created_at, finished_at`

func scanReleaseGroupRun(scan func(...any) error) (ReleaseGroupRun, error) {
	var r ReleaseGroupRun
	var created, finished string
	if err := scan(&r.ID, &r.Group, &r.Status, &r.Steps, &r.Actor, &created, &finished); err != nil {
		return r, err
	}
	r.CreatedAt, _ = time.Parse(appEventTimeFormat, created)
	r.FinishedAt, _ = time.Parse(appEventTimeFormat, finished)
	return r, nil
}

// ListReleaseGroupRuns returns a group's newest runs.
func (db *DB) ListReleaseGroupRuns(ctx context.Context, group string, limit int) ([]ReleaseGroupRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+releaseGroupRunColumns+` FROM release_group_runs WHERE group_name = ? ORDER BY created_at DESC LIMIT ?`, group, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list release group runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ReleaseGroupRun
	for rows.Next() {
		r, err := scanReleaseGroupRun(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan release group run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetReleaseGroupRun returns nil when the group has no such run.
func (db *DB) GetReleaseGroupRun(ctx context.Context, group, id string) (*ReleaseGroupRun, error) {
	r, err := scanReleaseGroupRun(db.QueryRowContext(ctx, `SELECT `+releaseGroupRunColumns+` FROM release_group_runs WHERE group_name = ? AND id = ?`, group, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get release group run: %w", err)
	}
	return &r, nil
}

// GetReleaseGroupRunByID returns nil when no run has this id.
func (db *DB) GetReleaseGroupRunByID(ctx context.Context, id string) (*ReleaseGroupRun, error) {
	r, err := scanReleaseGroupRun(db.reader().QueryRowContext(ctx, `SELECT `+releaseGroupRunColumns+` FROM release_group_runs WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get release group run by id: %w", err)
	}
	return &r, nil
}

// InterruptReleaseGroupRuns closes runs a restart left unfinished. A run waiting for approval
// has nothing in flight, so it stays and its approval can still release it.
func (db *DB) InterruptReleaseGroupRuns(ctx context.Context, at time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE release_group_runs SET status = 'failed', finished_at = ? WHERE status IN ('running', 'building')`, tsString(at)); err != nil {
		return fmt.Errorf("store: interrupt release group runs: %w", err)
	}
	return nil
}
