package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrAlertRouteNotFound is returned when no alert route has the given id.
var ErrAlertRouteNotFound = errors.New("store: alert route not found")

// AlertRoute sends matching alerts to one extra notification channel. Empty matchers match anything.
type AlertRoute struct {
	ID       string
	Name     string
	Position int
	Enabled  bool
	// Default routes carry no matchers and apply only when an alert would otherwise reach no channel.
	Default bool
	// Continue lets later routes match too; otherwise the first match wins.
	Continue  bool
	App       string
	ProjectID string
	TeamID    string
	Severity  string
	Kind      string
	ChannelID string
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const alertRouteColumns = `id, name, position, enabled, is_default, continue_match, app, project_id, team_id, severity, kind, channel_id, created_by, created_at, updated_at`

func scanAlertRoute(scan func(...any) error) (AlertRoute, error) {
	// ref: 1f409891c4f1
	var r AlertRoute
	var created, updated string
	if err := scan(&r.ID, &r.Name, &r.Position, &r.Enabled, &r.Default, &r.Continue, &r.App, &r.ProjectID, &r.TeamID,
		&r.Severity, &r.Kind, &r.ChannelID, &r.CreatedBy, &created, &updated); err != nil {
		return r, err
	}
	var err error
	if r.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return r, fmt.Errorf("store: alert route %q created_at: %w", r.ID, err)
	}
	if r.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated); err != nil {
		return r, fmt.Errorf("store: alert route %q updated_at: %w", r.ID, err)
	}
	return r, nil
}

// ListAlertRoutes returns every route in evaluation order: position, then age, then id.
func (db *DB) ListAlertRoutes(ctx context.Context) ([]AlertRoute, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+alertRouteColumns+` FROM alert_routes ORDER BY position, created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list alert routes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AlertRoute
	for rows.Next() {
		r, err := scanAlertRoute(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan alert route: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetAlertRoute returns one route or ErrAlertRouteNotFound.
func (db *DB) GetAlertRoute(ctx context.Context, id string) (*AlertRoute, error) {
	r, err := scanAlertRoute(db.QueryRowContext(ctx, `SELECT `+alertRouteColumns+` FROM alert_routes WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAlertRouteNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get alert route %q: %w", id, err)
	}
	return &r, nil
}

// SaveAlertRoute creates or replaces a route, keeping the original creator and creation time.
func (db *DB) SaveAlertRoute(ctx context.Context, r AlertRoute) error {
	now := time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	_, err := db.ExecContext(ctx, `INSERT INTO alert_routes (`+alertRouteColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, position = excluded.position, enabled = excluded.enabled,
			is_default = excluded.is_default, continue_match = excluded.continue_match, app = excluded.app,
			project_id = excluded.project_id, team_id = excluded.team_id, severity = excluded.severity,
			kind = excluded.kind, channel_id = excluded.channel_id, updated_at = excluded.updated_at`,
		r.ID, r.Name, r.Position, r.Enabled, r.Default, r.Continue, r.App, r.ProjectID, r.TeamID, r.Severity, r.Kind, r.ChannelID,
		r.CreatedBy, r.CreatedAt.UTC().Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save alert route %q: %w", r.ID, err)
	}
	return nil
}

// DeleteAlertRoute removes a route.
func (db *DB) DeleteAlertRoute(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM alert_routes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete alert route %q: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: delete alert route %q: %w", id, err)
	} else if n == 0 {
		return ErrAlertRouteNotFound
	}
	return nil
}
