package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Maintenance window scopes.
const (
	MaintenanceScopeAll     = "all"
	MaintenanceScopeProject = "project"
	MaintenanceScopeApp     = "app"
)

// ErrMaintenanceWindowNotFound is returned when a window id does not exist.
var ErrMaintenanceWindowNotFound = errors.New("store: maintenance window not found")

// MaintenanceWindow is one scheduled, one-off maintenance period.
type MaintenanceWindow struct {
	ID               string
	Title            string
	Message          string
	Scope            string
	Target           string
	StartsAt         time.Time
	EndsAt           time.Time
	Freeze           bool
	AnnounceLeadMins int
	AnnouncedAt      *time.Time
	CreatedBy        string
	CreatedAt        time.Time
	// Ongoing marks a window that has no real end yet; EndsAt is a placeholder.
	Ongoing bool
}

const maintenanceColumns = `id, title, message, scope, target, starts_at, ends_at, freeze,
	announce_lead_mins, announced_at, created_by, created_at, ongoing`

func scanMaintenanceWindow(row interface{ Scan(dest ...any) error }) (MaintenanceWindow, error) {
	var (
		w                                    MaintenanceWindow
		freeze, ongoing                      int
		startsAt, endsAt, announced, created string
	)
	if err := row.Scan(&w.ID, &w.Title, &w.Message, &w.Scope, &w.Target, &startsAt, &endsAt, &freeze,
		&w.AnnounceLeadMins, &announced, &w.CreatedBy, &created, &ongoing); err != nil {
		return MaintenanceWindow{}, err
	}
	w.Freeze, w.Ongoing = freeze != 0, ongoing != 0
	w.StartsAt, _ = parseStatusTime(startsAt)
	w.EndsAt, _ = parseStatusTime(endsAt)
	w.CreatedAt, _ = parseStatusTime(created)
	if announced != "" {
		if t, err := parseStatusTime(announced); err == nil {
			w.AnnouncedAt = &t
		}
	}
	return w, nil
}

// NewMaintenanceWindowID mints an id for a window whose alert silence is saved before it.
func NewMaintenanceWindowID() (string, error) { return NewStatusID("mw_") }

// InsertMaintenanceWindow stores w, minting its id unless the caller already did.
func (db *DB) InsertMaintenanceWindow(ctx context.Context, w MaintenanceWindow) (MaintenanceWindow, error) {
	if w.ID == "" {
		id, err := NewMaintenanceWindowID()
		if err != nil {
			return MaintenanceWindow{}, err
		}
		w.ID = id
	}
	w.CreatedAt = time.Now().UTC()
	freeze := 0
	if w.Freeze {
		freeze = 1
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO maintenance_windows (`+maintenanceColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)
	`, w.ID, w.Title, w.Message, w.Scope, w.Target, statusTime(w.StartsAt), statusTime(w.EndsAt), freeze,
		w.AnnounceLeadMins, w.CreatedBy, statusTime(w.CreatedAt), boolInt(w.Ongoing))
	if err != nil {
		return MaintenanceWindow{}, fmt.Errorf("store: insert maintenance window: %w", err)
	}
	return w, nil
}

// ListMaintenanceWindows returns windows ending at or after since, soonest first.
func (db *DB) ListMaintenanceWindows(ctx context.Context, since time.Time) ([]MaintenanceWindow, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+maintenanceColumns+` FROM maintenance_windows
		WHERE ends_at >= ? ORDER BY starts_at ASC, id ASC
	`, statusTime(since))
	if err != nil {
		return nil, fmt.Errorf("store: list maintenance windows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []MaintenanceWindow
	for rows.Next() {
		w, err := scanMaintenanceWindow(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan maintenance window: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate maintenance windows: %w", err)
	}
	return out, nil
}

// GetMaintenanceWindow returns one window or ErrMaintenanceWindowNotFound.
func (db *DB) GetMaintenanceWindow(ctx context.Context, id string) (MaintenanceWindow, error) {
	w, err := scanMaintenanceWindow(db.QueryRowContext(ctx, `SELECT `+maintenanceColumns+` FROM maintenance_windows WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return MaintenanceWindow{}, ErrMaintenanceWindowNotFound
	}
	if err != nil {
		return MaintenanceWindow{}, fmt.Errorf("store: get maintenance window: %w", err)
	}
	return w, nil
}

// ChangeMaintenanceWindow saves w's title, message and end. It reports false, changing nothing, when the
// window is gone, already over at now, belongs to domain maintenance, or no longer ends at readEnd.
func (db *DB) ChangeMaintenanceWindow(ctx context.Context, w MaintenanceWindow, readEnd, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE maintenance_windows SET title = ?, message = ?, ends_at = ?
		WHERE id = ? AND ongoing = 0 AND ends_at > ? AND ends_at = ?
		  AND NOT EXISTS (SELECT 1 FROM domain_maintenance d WHERE d.window_id = maintenance_windows.id)
	`, w.Title, w.Message, statusTime(w.EndsAt), w.ID, statusTime(now), statusTime(readEnd))
	if err != nil {
		return false, fmt.Errorf("store: change maintenance window: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: change maintenance window rows: %w", err)
	}
	return n > 0, nil
}

// MaintenanceWindowDomains maps each window that domain maintenance owns to its domain.
func (db *DB) MaintenanceWindowDomains(ctx context.Context) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT window_id, domain FROM domain_maintenance WHERE window_id != ''`)
	if err != nil {
		return nil, fmt.Errorf("store: list maintenance window domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, domain string
		if err := rows.Scan(&id, &domain); err != nil {
			return nil, fmt.Errorf("store: scan maintenance window domain: %w", err)
		}
		out[id] = domain
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate maintenance window domains: %w", err)
	}
	return out, nil
}

// DeleteMaintenanceWindow removes a window.
func (db *DB) DeleteMaintenanceWindow(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM maintenance_windows WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete maintenance window: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrMaintenanceWindowNotFound
	}
	return nil
}

// MarkMaintenanceAnnounced records that the lead-time notice went out.
func (db *DB) MarkMaintenanceAnnounced(ctx context.Context, id string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE maintenance_windows SET announced_at = ? WHERE id = ?`, statusTime(at), id)
	if err != nil {
		return fmt.Errorf("store: mark maintenance announced: %w", err)
	}
	return nil
}

// FreezeMaintenanceWindows returns the freeze-enabled windows that apply to
// serviceName and have not ended, as one-shot cron windows the existing
// freeze evaluation understands.
func (db *DB) FreezeMaintenanceWindows(ctx context.Context, serviceName string, now time.Time) ([]DeployFreezeWindow, error) {
	var project sql.NullString
	err := db.QueryRowContext(ctx, `SELECT project_id FROM desired_services WHERE name = ?`, serviceName).Scan(&project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("store: freeze maintenance project lookup: %w", err)
	}
	return db.freezeMaintenanceWindows(ctx, serviceName, project.String, now)
}

// ProjectFreezeMaintenanceWindows is FreezeMaintenanceWindows for work that runs in a project without an app.
func (db *DB) ProjectFreezeMaintenanceWindows(ctx context.Context, projectID string, now time.Time) ([]DeployFreezeWindow, error) {
	return db.freezeMaintenanceWindows(ctx, "", projectID, now)
}

func (db *DB) freezeMaintenanceWindows(ctx context.Context, serviceName, projectID string, now time.Time) ([]DeployFreezeWindow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+maintenanceColumns+` FROM maintenance_windows
		WHERE freeze = 1 AND ends_at > ?
		  AND (scope = 'all' OR (scope = 'app' AND target = ? AND target != '') OR (scope = 'project' AND target = ? AND target != ''))
	`, statusTime(now), serviceName, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list freeze maintenance windows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployFreezeWindow
	for rows.Next() {
		w, err := scanMaintenanceWindow(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan freeze maintenance window: %w", err)
		}
		s := w.StartsAt.UTC()
		out = append(out, DeployFreezeWindow{
			ID:       w.ID,
			Scope:    DeployFreezeScopeGlobal,
			Cron:     fmt.Sprintf("%d %d %d %d *", s.Minute(), s.Hour(), s.Day(), int(s.Month())),
			Duration: w.EndsAt.Sub(s).Truncate(time.Minute),
			Timezone: "UTC",
			Reason:   "maintenance: " + w.Title,
		})
	}
	return out, rows.Err()
}

// ListAllDeployFreezeWindows returns every recurring freeze window, any scope.
func (db *DB) ListAllDeployFreezeWindows(ctx context.Context) ([]DeployFreezeWindow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, scope, cron, duration_seconds, timezone, reason, created_at
		FROM deploy_freeze_windows ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("store: list all deploy freeze windows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeployFreezeWindow
	for rows.Next() {
		var (
			w         DeployFreezeWindow
			seconds   int64
			createdAt string
		)
		if err := rows.Scan(&w.ID, &w.Scope, &w.Cron, &seconds, &w.Timezone, &w.Reason, &createdAt); err != nil {
			return nil, fmt.Errorf("store: scan deploy freeze window: %w", err)
		}
		w.Duration = time.Duration(seconds) * time.Second
		w.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		out = append(out, w)
	}
	return out, rows.Err()
}

// EndOngoingMaintenanceWindow turns an ongoing window into a completed one
// ending at at, so the status page lists it as resolved. Missing is a no-op.
func (db *DB) EndOngoingMaintenanceWindow(ctx context.Context, id string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE maintenance_windows SET ongoing = 0, ends_at = ? WHERE id = ? AND ongoing = 1`, statusTime(at), id)
	if err != nil {
		return fmt.Errorf("store: end ongoing maintenance window: %w", err)
	}
	return nil
}
