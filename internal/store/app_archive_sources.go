package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Archive source kinds.
const (
	ArchiveSourceURL     = "url"
	ArchiveSourceRelease = "release"
)

// AppArchiveSource deploys an app from a release asset or archive URL.
type AppArchiveSource struct {
	AppName, Kind, URL, Repo, Asset, SHA256, BuildType string
	// EnabledBy is who automatic release deploys run as.
	EnabledByType, EnabledByID string
	LastVersion, LastError     string
	CheckedAt                  time.Time
}

const appArchiveSourceColumns = `app_name, kind, url, repo, asset, sha256, build_type, enabled_by_type, enabled_by_id, last_version, last_error, checked_at`

// SaveAppArchiveSource inserts or replaces an app's source.
func (db *DB) SaveAppArchiveSource(ctx context.Context, s AppArchiveSource) error {
	// ref: 58ada0972073
	checked := ""
	if !s.CheckedAt.IsZero() {
		checked = tsString(s.CheckedAt)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO app_archive_sources (`+appArchiveSourceColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.AppName, s.Kind, s.URL, s.Repo, s.Asset, s.SHA256, s.BuildType, s.EnabledByType, s.EnabledByID, s.LastVersion, s.LastError, checked); err != nil {
		return fmt.Errorf("store: save archive source: %w", err)
	}
	return nil
}

// SaveAppArchiveResult records the outcome of a check. A source that was removed or changed since s was
// read is left alone, so a slow download never brings it back.
func (db *DB) SaveAppArchiveResult(ctx context.Context, s AppArchiveSource) error {
	if _, err := db.ExecContext(ctx, `UPDATE app_archive_sources SET last_version = ?, last_error = ?, checked_at = ?
		WHERE app_name = ? AND kind = ? AND url = ? AND repo = ? AND asset = ? AND sha256 = ? AND build_type = ?`,
		s.LastVersion, s.LastError, tsString(s.CheckedAt), s.AppName, s.Kind, s.URL, s.Repo, s.Asset, s.SHA256, s.BuildType); err != nil {
		return fmt.Errorf("store: save archive result: %w", err)
	}
	return nil
}

func scanAppArchiveSource(scan func(...any) error) (AppArchiveSource, error) {
	var s AppArchiveSource
	var checked string
	if err := scan(&s.AppName, &s.Kind, &s.URL, &s.Repo, &s.Asset, &s.SHA256, &s.BuildType, &s.EnabledByType, &s.EnabledByID, &s.LastVersion, &s.LastError, &checked); err != nil {
		return s, err
	}
	s.CheckedAt, _ = time.Parse(appEventTimeFormat, checked)
	return s, nil
}

// GetAppArchiveSource returns nil when the app has none.
func (db *DB) GetAppArchiveSource(ctx context.Context, app string) (*AppArchiveSource, error) {
	s, err := scanAppArchiveSource(db.QueryRowContext(ctx, `SELECT `+appArchiveSourceColumns+` FROM app_archive_sources WHERE app_name = ?`, app).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get archive source: %w", err)
	}
	return &s, nil
}

// ListReleaseArchiveSources returns the sources that follow new releases.
func (db *DB) ListReleaseArchiveSources(ctx context.Context) ([]AppArchiveSource, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+appArchiveSourceColumns+` FROM app_archive_sources WHERE kind = ? ORDER BY app_name`, ArchiveSourceRelease)
	if err != nil {
		return nil, fmt.Errorf("store: list archive sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppArchiveSource
	for rows.Next() {
		s, err := scanAppArchiveSource(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan archive source: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteAppArchiveSource removes an app's source.
func (db *DB) DeleteAppArchiveSource(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_archive_sources WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete archive source: %w", err)
	}
	return nil
}
