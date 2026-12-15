package preview

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/timeutil"
)

const recordColumns = `deployment_id, app_name, path, bytes, width, height, status, reason, detail, http_status, source, meta, captured_at, last_viewed_at`

// SQLStore implements Store over the control plane database.
type SQLStore struct{ db *store.DB }

// NewSQLStore wraps db.
func NewSQLStore(db *store.DB) *SQLStore { return &SQLStore{db: db} }

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) time.Time { return timeutil.ParseOrZero(s) }

// GetPreviewSettings returns the stored settings, or the zero value when none exist.
func (s *SQLStore) GetPreviewSettings(ctx context.Context, app string) (AppSettings, error) {
	var out AppSettings
	var mode string
	err := s.db.QueryRowContext(ctx, `SELECT enabled, mode, path, wait_ms FROM deploy_preview_settings WHERE app_name = ?`, app).Scan(&out.Enabled, &mode, &out.Path, &out.WaitMS)
	if errors.Is(err, sql.ErrNoRows) {
		return AppSettings{App: app, Path: DefaultPath}, nil
	}
	if err != nil {
		return AppSettings{}, fmt.Errorf("store: get preview settings for %q: %w", app, err)
	}
	out.App = app
	out.Mode = Mode(mode)
	out.Normalize(ModeOff, true)
	return out, nil
}

// ListPreviewSettings returns every stored settings row by app, for list pages.
func (s *SQLStore) ListPreviewSettings(ctx context.Context) (map[string]AppSettings, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT app_name, enabled, mode, path, wait_ms FROM deploy_preview_settings`)
	if err != nil {
		return nil, fmt.Errorf("store: list preview settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]AppSettings{}
	for rows.Next() {
		var a AppSettings
		var mode string
		if err := rows.Scan(&a.App, &a.Enabled, &mode, &a.Path, &a.WaitMS); err != nil {
			return nil, fmt.Errorf("store: scan preview settings: %w", err)
		}
		a.Mode = Mode(mode)
		a.Normalize(ModeOff, true)
		out[a.App] = a
	}
	return out, rows.Err()
}

// ListPreviewState returns the state values whose key starts with prefix.
func (s *SQLStore) ListPreviewState(ctx context.Context, prefix string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM deploy_preview_state WHERE key >= ? AND key < ?`, prefix, prefix+"\U0010FFFF")
	if err != nil {
		return nil, fmt.Errorf("store: list preview state: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("store: scan preview state: %w", err)
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SavePreviewSettings upserts settings. The legacy enabled column stays true
// only for screenshot mode, so an older binary reading it behaves the same.
func (s *SQLStore) SavePreviewSettings(ctx context.Context, a AppSettings) error {
	a.Normalize(ModeOff, true)
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO deploy_preview_settings (app_name, enabled, mode, path, wait_ms, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET enabled = excluded.enabled, mode = excluded.mode, path = excluded.path, wait_ms = excluded.wait_ms, updated_at = excluded.updated_at
	`, a.App, a.Mode == ModeScreenshot, string(a.Mode), a.Path, a.WaitMS, fmtTime(time.Now()))
	if err != nil {
		return fmt.Errorf("store: save preview settings for %q: %w", a.App, err)
	}
	return nil
}

// DeletePreviewSettings removes an app's settings, returning it to the default off state.
func (s *SQLStore) DeletePreviewSettings(ctx context.Context, app string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM deploy_preview_settings WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete preview settings for %q: %w", app, err)
	}
	return nil
}

// LatestServingDeployment is LatestSucceededDeployment restricted to attempts
// the controller has observed serving, so a preview is never filed under a
// release that has not replaced the old one yet.
func (s *SQLStore) LatestServingDeployment(ctx context.Context, service, image string) (string, error) {
	q := `SELECT id FROM deploy_attempts WHERE service_name = ? AND status = ? AND rollout_state = ?`
	args := []any{service, store.DeployAttemptStatusSucceeded, store.RolloutStateServing}
	if image != "" {
		q += ` AND image = ?`
		args = append(args, image)
	}
	var id string
	err := s.db.QueryRowContext(ctx, q+` ORDER BY started_at DESC LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: latest serving deployment of %q: %w", service, err)
	}
	return id, nil
}

// UpsertPreviewRecord inserts or replaces a record, keeping its view time.
func (s *SQLStore) UpsertPreviewRecord(ctx context.Context, r Record) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO deploy_previews (`+recordColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(deployment_id) DO UPDATE SET app_name = excluded.app_name, path = excluded.path, bytes = excluded.bytes,
			width = excluded.width, height = excluded.height, status = excluded.status, reason = excluded.reason,
			detail = excluded.detail, http_status = excluded.http_status, source = excluded.source, meta = excluded.meta, captured_at = excluded.captured_at
	`, r.DeploymentID, r.App, r.Path, r.Bytes, r.Width, r.Height, r.Status, r.Reason, r.Detail, r.HTTPStatus, sourceOrDefault(r.Source), r.Meta, fmtTime(r.CapturedAt), fmtTime(r.LastViewedAt))
	if err != nil {
		return fmt.Errorf("store: upsert preview record %q: %w", r.DeploymentID, err)
	}
	return nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanRecord(sc rowScanner) (Record, error) {
	var r Record
	var captured, viewed string
	if err := sc.Scan(&r.DeploymentID, &r.App, &r.Path, &r.Bytes, &r.Width, &r.Height, &r.Status, &r.Reason, &r.Detail, &r.HTTPStatus, &r.Source, &r.Meta, &captured, &viewed); err != nil {
		return Record{}, err
	}
	r.CapturedAt, r.LastViewedAt = parseTime(captured), parseTime(viewed)
	return r, nil
}

// GetPreviewRecord returns one record, or nil when absent.
func (s *SQLStore) GetPreviewRecord(ctx context.Context, deploymentID string) (*Record, error) {
	r, err := scanRecord(s.db.QueryRowContext(ctx, `SELECT `+recordColumns+` FROM deploy_previews WHERE deployment_id = ?`, deploymentID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get preview record %q: %w", deploymentID, err)
	}
	return &r, nil
}

func (s *SQLStore) queryRecords(ctx context.Context, where string, args ...any) ([]Record, error) {
	return s.queryRecordsTail(ctx, where, "", args...)
}

func (s *SQLStore) queryRecordsTail(ctx context.Context, where, tail string, args ...any) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+recordColumns+` FROM deploy_previews `+where+` ORDER BY captured_at DESC, deployment_id DESC`+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query preview records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview record: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview records: %w", err)
	}
	return out, nil
}

// ListPreviewRecords lists one app's records, newest first.
func (s *SQLStore) ListPreviewRecords(ctx context.Context, app string) ([]Record, error) {
	return s.queryRecords(ctx, `WHERE app_name = ?`, app)
}

// ListPreviewRecordsPage is ListPreviewRecords bounded in SQL; a negative limit reads every row.
func (s *SQLStore) ListPreviewRecordsPage(ctx context.Context, app string, limit, offset int) ([]Record, error) {
	return s.queryRecordsTail(ctx, `WHERE app_name = ?`, ` LIMIT ? OFFSET ?`, app, limit, max(offset, 0))
}

// CountPreviewRecords returns how many records app has, for X-Total-Count.
func (s *SQLStore) CountPreviewRecords(ctx context.Context, app string) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_previews WHERE app_name = ?`, app).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count preview records for %q: %w", app, err)
	}
	return n, nil
}

// ListPreviewRecordsMany lists the records of several apps in one query, newest first.
func (s *SQLStore) ListPreviewRecordsMany(ctx context.Context, apps []string) ([]Record, error) {
	if len(apps) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(apps)
	if err != nil {
		return nil, fmt.Errorf("store: encode preview apps: %w", err)
	}
	return s.queryRecords(ctx, `WHERE app_name IN (SELECT value FROM json_each(?))`, string(raw))
}

// ListAllPreviewRecords lists every record, newest first.
func (s *SQLStore) ListAllPreviewRecords(ctx context.Context) ([]Record, error) {
	return s.queryRecords(ctx, ``)
}

// DeletePreviewRecords removes records by deployment ID.
func (s *SQLStore) DeletePreviewRecords(ctx context.Context, ids []string) error {
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		q := `DELETE FROM deploy_previews WHERE deployment_id IN (?` + strings.Repeat(",?", len(part)-1) + `)`
		if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("store: delete preview records: %w", err)
		}
	}
	return nil
}

// TouchPreviewViewed stamps the last time a preview image was served.
func (s *SQLStore) TouchPreviewViewed(ctx context.Context, deploymentID string, at time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE deploy_previews SET last_viewed_at = ? WHERE deployment_id = ?`, fmtTime(at), deploymentID); err != nil {
		return fmt.Errorf("store: touch preview %q: %w", deploymentID, err)
	}
	return nil
}

// GetPreviewState reads one state value, "" when unset.
func (s *SQLStore) GetPreviewState(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM deploy_preview_state WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: get preview state %q: %w", key, err)
	}
	return v, nil
}

// SetPreviewState writes one state value.
func (s *SQLStore) SetPreviewState(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO deploy_preview_state (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("store: set preview state %q: %w", key, err)
	}
	return nil
}

// LatestSucceededDeployment returns the newest succeeded deploy attempt of
// service, restricted to image when non-empty. "" means none.
func (s *SQLStore) LatestSucceededDeployment(ctx context.Context, service, image string) (string, error) {
	q := `SELECT id FROM deploy_attempts WHERE service_name = ? AND status = ?`
	args := []any{service, store.DeployAttemptStatusSucceeded}
	if image != "" {
		q += ` AND image = ?`
		args = append(args, image)
	}
	var id string
	err := s.db.QueryRowContext(ctx, q+` ORDER BY started_at DESC LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: latest succeeded deployment of %q: %w", service, err)
	}
	return id, nil
}

func sourceOrDefault(src string) string {
	if src == "" {
		return SourceScreenshot
	}
	return src
}
