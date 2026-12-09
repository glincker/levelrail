package store

import (
	"context"
	"fmt"
	"time"
)

// BaseImage is one base image of an app's newest Dockerfile build and the last check of its tag.
type BaseImage struct {
	App    string
	Ref    string
	Digest string
	// Image is the built tag, so a record is ignored once the app runs something else.
	Image      string
	AttemptID  string
	CommitSHA  string
	RecordedAt time.Time

	LatestDigest string
	CheckedAt    time.Time
	CheckError   string
	// ScannedDigest is the newer digest OldCounts and NewCounts compare against.
	ScannedDigest string
	OldCounts     string
	NewCounts     string
}

// ReplaceBaseImages swaps app's records for the ones of a new build; none clears them.
func (db *DB) ReplaceBaseImages(ctx context.Context, app string, rows []BaseImage) error {
	// ref: 7386139213e4
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: replace base images: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_base_images WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: replace base images: %w", err)
	}
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_base_images (app_name, ref, digest, image, attempt_id, commit_sha, recorded_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, app, r.Ref, r.Digest, r.Image, r.AttemptID, r.CommitSHA, formatBaseTime(r.RecordedAt)); err != nil {
			return fmt.Errorf("store: save base image: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: replace base images: %w", err)
	}
	return nil
}

// ListBaseImages returns app's records, or every app's when app is empty, least recently checked first.
func (db *DB) ListBaseImages(ctx context.Context, app string) ([]BaseImage, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name, ref, digest, image, attempt_id, commit_sha, recorded_at,
		latest_digest, checked_at, check_error, scanned_digest, old_counts, new_counts
		FROM app_base_images WHERE ? = '' OR app_name = ? ORDER BY checked_at, app_name, ref`, app, app)
	if err != nil {
		return nil, fmt.Errorf("store: list base images: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BaseImage
	for rows.Next() {
		var r BaseImage
		var recorded, checked string
		if err := rows.Scan(&r.App, &r.Ref, &r.Digest, &r.Image, &r.AttemptID, &r.CommitSHA, &recorded,
			&r.LatestDigest, &checked, &r.CheckError, &r.ScannedDigest, &r.OldCounts, &r.NewCounts); err != nil {
			return nil, fmt.Errorf("store: scan base image: %w", err)
		}
		r.RecordedAt, _ = time.Parse(time.RFC3339, recorded)
		r.CheckedAt, _ = time.Parse(time.RFC3339, checked)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list base images: %w", err)
	}
	return out, nil
}

// SaveBaseImageCheck stores a check result. It matches the built digest so a
// check that raced a new build never lands on the new record.
func (db *DB) SaveBaseImageCheck(ctx context.Context, r BaseImage) error {
	_, err := db.ExecContext(ctx, `UPDATE app_base_images SET latest_digest = ?, checked_at = ?, check_error = ?,
		scanned_digest = ?, old_counts = ?, new_counts = ? WHERE app_name = ? AND ref = ? AND digest = ?`,
		r.LatestDigest, formatBaseTime(r.CheckedAt), r.CheckError, r.ScannedDigest, r.OldCounts, r.NewCounts, r.App, r.Ref, r.Digest)
	if err != nil {
		return fmt.Errorf("store: save base image check: %w", err)
	}
	return nil
}

// DeleteBaseImagesForApp drops a deleted app's records.
func (db *DB) DeleteBaseImagesForApp(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_base_images WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete base images: %w", err)
	}
	return nil
}

func formatBaseTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
