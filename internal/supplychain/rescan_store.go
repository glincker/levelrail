package supplychain

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// RescanRow is the critical-finding baseline of the release an app serves, with the last rescan result.
type RescanRow struct {
	App       string
	AttemptID string
	Baseline  []string
	Current   []string
	ScannedAt time.Time
}

// NewCriticals returns the findings in Current that the baseline did not have.
func (r RescanRow) NewCriticals() []string {
	known := map[string]bool{}
	for _, id := range r.Baseline {
		known[id] = true
	}
	var out []string
	for _, id := range r.Current {
		if !known[id] {
			out = append(out, id)
		}
	}
	return out
}

// RescanStore persists rescan baselines and finds the release an app serves; *SQLStore satisfies it.
type RescanStore interface {
	// RescanApps lists apps that have a stored record, least recently rescanned first.
	RescanApps(ctx context.Context) ([]string, error)
	// ServingAttempt is the newest succeeded deploy attempt of app, or "" when none.
	ServingAttempt(ctx context.Context, app string) (string, error)
	GetRescan(ctx context.Context, app string) (RescanRow, bool, error)
	SaveRescan(ctx context.Context, r RescanRow) error
	ListRescans(ctx context.Context) ([]RescanRow, error)
}

var _ RescanStore = (*SQLStore)(nil)

// RescanApps implements RescanStore.
func (s *SQLStore) RescanApps(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.app_name FROM (SELECT DISTINCT app_name FROM deploy_supply_chain) d
		LEFT JOIN supply_chain_rescan r ON r.app_name = d.app_name
		ORDER BY COALESCE(r.scanned_at, ''), d.app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list rescan apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, fmt.Errorf("store: scan rescan app: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ServingAttempt implements RescanStore.
func (s *SQLStore) ServingAttempt(ctx context.Context, app string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM deploy_attempts WHERE service_name = ? AND status = ? ORDER BY started_at DESC LIMIT 1`,
		app, store.DeployAttemptStatusSucceeded).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: serving attempt of %q: %w", app, err)
	}
	return id, nil
}

func decodeIDs(s string) []string {
	var out []string
	_ = json.Unmarshal([]byte(s), &out)
	return out
}

func encodeIDs(ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func scanRescan(sc func(...any) error) (RescanRow, error) {
	var r RescanRow
	var base, cur, at string
	if err := sc(&r.App, &r.AttemptID, &base, &cur, &at); err != nil {
		return RescanRow{}, err
	}
	r.Baseline, r.Current, r.ScannedAt = decodeIDs(base), decodeIDs(cur), parseTime(at)
	return r, nil
}

// GetRescan implements RescanStore.
func (s *SQLStore) GetRescan(ctx context.Context, app string) (RescanRow, bool, error) {
	row := s.db.QueryRowContext(ctx, `SELECT app_name, attempt_id, baseline_ids, current_ids, scanned_at FROM supply_chain_rescan WHERE app_name = ?`, app)
	r, err := scanRescan(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return RescanRow{}, false, nil
	}
	if err != nil {
		return RescanRow{}, false, fmt.Errorf("store: get rescan of %q: %w", app, err)
	}
	return r, true, nil
}

// SaveRescan implements RescanStore.
func (s *SQLStore) SaveRescan(ctx context.Context, r RescanRow) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO supply_chain_rescan (app_name, attempt_id, baseline_ids, current_ids, scanned_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET attempt_id = excluded.attempt_id, baseline_ids = excluded.baseline_ids, current_ids = excluded.current_ids, scanned_at = excluded.scanned_at`,
		r.App, r.AttemptID, encodeIDs(r.Baseline), encodeIDs(r.Current), fmtTime(r.ScannedAt))
	if err != nil {
		return fmt.Errorf("store: save rescan of %q: %w", r.App, err)
	}
	return nil
}

// ListRescans implements RescanStore.
func (s *SQLStore) ListRescans(ctx context.Context) ([]RescanRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT app_name, attempt_id, baseline_ids, current_ids, scanned_at FROM supply_chain_rescan ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list rescans: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RescanRow
	for rows.Next() {
		r, err := scanRescan(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan rescan row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
