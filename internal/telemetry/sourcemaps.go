package telemetry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrSourceMapFiles means a release already holds as many files as allowed.
var ErrSourceMapFiles = errors.New("telemetry: too many source map files in this release")

// ErrSourceMapSpace means one release alone would exceed the app's byte budget.
var ErrSourceMapSpace = errors.New("telemetry: source maps of this release exceed the app's space limit")

// SourceMap describes one stored map; the map itself is read separately.
type SourceMap struct {
	Release    string `json:"release"`
	File       string `json:"file"`
	SizeBytes  int64  `json:"size_bytes"`
	UploadedNs int64  `json:"uploaded_ns"`
}

// SourceMapLimits bounds what one app may keep.
type SourceMapLimits struct {
	Releases        int
	FilesPerRelease int
	AppBytes        int64
}

// PutSourceMap stores or replaces one map, then drops the app's releases beyond the newest ones.
func (db *DB) PutSourceMap(ctx context.Context, resourceID, release, file string, data []byte, lim SourceMapLimits, now time.Time) (pruned []string, err error) {
	// ref: 51e8c4760d74
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("telemetry: source map begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM source_maps WHERE resource_id = ? AND release = ? AND file <> ?`,
		resourceID, release, file).Scan(&others); err != nil {
		return nil, fmt.Errorf("telemetry: source map count: %w", err)
	}
	if others >= lim.FilesPerRelease {
		return nil, ErrSourceMapFiles
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO source_maps (resource_id, release, file, size_bytes, uploaded_ns, map)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (resource_id, release, file) DO UPDATE SET
			size_bytes = excluded.size_bytes, uploaded_ns = excluded.uploaded_ns, map = excluded.map`,
		resourceID, release, file, len(data), now.UnixNano(), data); err != nil {
		return nil, fmt.Errorf("telemetry: source map write: %w", err)
	}
	if pruned, err = staleSourceMapReleases(ctx, tx, resourceID, release, lim.Releases); err != nil {
		return nil, err
	}
	for _, old := range pruned {
		if _, err := tx.ExecContext(ctx, `DELETE FROM source_maps WHERE resource_id = ? AND release = ?`, resourceID, old); err != nil {
			return nil, fmt.Errorf("telemetry: source map prune: %w", err)
		}
	}
	over, err := trimSourceMapSpace(ctx, tx, resourceID, release, lim.AppBytes)
	if err != nil {
		return nil, err
	}
	pruned = append(pruned, over...)
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("telemetry: source map commit: %w", err)
	}
	return pruned, nil
}

// trimSourceMapSpace drops the oldest releases until the app fits its byte budget.
func trimSourceMapSpace(ctx context.Context, tx *sql.Tx, resourceID, current string, budget int64) ([]string, error) {
	var dropped []string
	for budget > 0 {
		var total int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM source_maps WHERE resource_id = ?`, resourceID).Scan(&total); err != nil {
			return nil, fmt.Errorf("telemetry: source map size: %w", err)
		}
		if total <= budget {
			break
		}
		var oldest string
		err := tx.QueryRowContext(ctx, `SELECT release FROM source_maps WHERE resource_id = ? AND release <> ?
			GROUP BY release ORDER BY MAX(uploaded_ns), release LIMIT 1`, resourceID, current).Scan(&oldest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSourceMapSpace
		}
		if err != nil {
			return nil, fmt.Errorf("telemetry: source map oldest release: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM source_maps WHERE resource_id = ? AND release = ?`, resourceID, oldest); err != nil {
			return nil, fmt.Errorf("telemetry: source map space prune: %w", err)
		}
		dropped = append(dropped, oldest)
	}
	return dropped, nil
}

// DeleteSourceMapsBefore removes maps uploaded up to cutoff, which keeps those
// of a newer app that reused a deleted app's name.
func (db *DB) DeleteSourceMapsBefore(ctx context.Context, resourceID string, cutoff time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM source_maps WHERE resource_id = ? AND uploaded_ns <= ?`, resourceID, cutoff.UnixNano()); err != nil {
		return fmt.Errorf("telemetry: delete old source maps: %w", err)
	}
	return nil
}

// staleSourceMapReleases lists the releases beyond keep, never including the one just written.
func staleSourceMapReleases(ctx context.Context, tx *sql.Tx, resourceID, current string, keep int) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT release FROM source_maps WHERE resource_id = ? AND release <> ?
		GROUP BY release ORDER BY MAX(uploaded_ns) DESC, release DESC LIMIT -1 OFFSET ?`, resourceID, current, max(keep-1, 0))
	if err != nil {
		return nil, fmt.Errorf("telemetry: source map releases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, fmt.Errorf("telemetry: source map release scan: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: source map releases: %w", err)
	}
	return out, nil
}

// ListSourceMaps returns an app's maps, newest first, optionally for one release.
func (db *DB) ListSourceMaps(ctx context.Context, resourceID, release string) ([]SourceMap, error) {
	rows, err := db.QueryContext(ctx, `SELECT release, file, size_bytes, uploaded_ns FROM source_maps
		WHERE resource_id = ? AND (? = '' OR release = ?) ORDER BY uploaded_ns DESC, release, file`, resourceID, release, release)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list source maps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []SourceMap{}
	for rows.Next() {
		var m SourceMap
		if err := rows.Scan(&m.Release, &m.File, &m.SizeBytes, &m.UploadedNs); err != nil {
			return nil, fmt.Errorf("telemetry: scan source map: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: list source maps: %w", err)
	}
	return out, nil
}

// GetSourceMap returns the stored map for one minified file of a release.
func (db *DB) GetSourceMap(ctx context.Context, resourceID, release, file string) ([]byte, bool, error) {
	var data []byte
	err := db.QueryRowContext(ctx, `SELECT map FROM source_maps WHERE resource_id = ? AND release = ? AND file = ?`,
		resourceID, release, file).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("telemetry: get source map: %w", err)
	}
	return data, true, nil
}

// DeleteSourceMaps removes one release's maps and returns how many there were.
func (db *DB) DeleteSourceMaps(ctx context.Context, resourceID, release string) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM source_maps WHERE resource_id = ? AND release = ?`, resourceID, release)
	if err != nil {
		return 0, fmt.Errorf("telemetry: delete source maps: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("telemetry: delete source maps rows: %w", err)
	}
	return n, nil
}

// DeleteAllSourceMaps removes every map of an app, so a later app of the same name starts clean.
func (db *DB) DeleteAllSourceMaps(ctx context.Context, resourceID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM source_maps WHERE resource_id = ?`, resourceID); err != nil {
		return fmt.Errorf("telemetry: delete app source maps: %w", err)
	}
	return nil
}
