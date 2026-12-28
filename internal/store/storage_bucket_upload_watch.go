package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// BucketUploadWatch tracks one issued presigned upload URL until it expires.
type BucketUploadWatch struct {
	ID               string
	BucketID         string
	Key              string // full scoped key in the backend bucket
	IssuedAt         time.Time
	ExpiresAt        time.Time
	LastSeenModified *time.Time
	LastSeenETag     string
}

// AddBucketUploadWatch upserts a watch (one row per bucket and key) and trims the oldest rows past the per bucket and global caps,
// so a presign never fails on a cap. A new row starts as just checked, which keeps the check queue fair under a presign flood.
func (db *DB) AddBucketUploadWatch(ctx context.Context, w BucketUploadWatch, maxRows, totalMax int) error {
	// ref: e46c8d653181
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: add upload watch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO storage_bucket_upload_watch (id, bucket_id, object_key, issued_at, expires_at, last_checked_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (bucket_id, object_key) DO UPDATE SET expires_at = MAX(expires_at, excluded.expires_at)`,
		w.ID, w.BucketID, w.Key, w.IssuedAt.UnixNano(), w.ExpiresAt.UnixNano(), w.IssuedAt.UnixNano()); err != nil {
		return fmt.Errorf("store: insert upload watch: %w", err)
	}
	if maxRows > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM storage_bucket_upload_watch WHERE bucket_id = ? AND id IN (
			SELECT id FROM storage_bucket_upload_watch WHERE bucket_id = ? ORDER BY expires_at DESC, id DESC LIMIT -1 OFFSET ?)`,
			w.BucketID, w.BucketID, maxRows); err != nil {
			return fmt.Errorf("store: trim upload watch: %w", err)
		}
	}
	if totalMax > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM storage_bucket_upload_watch WHERE id IN (
			SELECT id FROM storage_bucket_upload_watch ORDER BY expires_at DESC, id DESC LIMIT -1 OFFSET ?)`, totalMax); err != nil {
			return fmt.Errorf("store: trim upload watch total: %w", err)
		}
	}
	return tx.Commit()
}

// HasBucketUploadWatch reports whether a watch exists for the key, a cheap indexed lookup.
func (db *DB) HasBucketUploadWatch(ctx context.Context, bucketID, key string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM storage_bucket_upload_watch WHERE bucket_id = ? AND object_key = ? LIMIT 1`, bucketID, key).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: lookup upload watch: %w", err)
	}
	return true, nil
}

// RecordBucketUploadWatchSeen stores the object version a console upload wrote, so the watcher does not report it a second time.
func (db *DB) RecordBucketUploadWatchSeen(ctx context.Context, bucketID, key string, modified time.Time, etag string) error {
	if _, err := db.ExecContext(ctx, `UPDATE storage_bucket_upload_watch SET last_seen_modified = ?, last_seen_etag = ? WHERE bucket_id = ? AND object_key = ?`,
		statusTime(modified), etag, bucketID, key); err != nil {
		return fmt.Errorf("store: record upload watch seen: %w", err)
	}
	return nil
}

// NextBucketUploadWatches returns up to limit rows, least recently checked first, so a large table is covered across passes.
func (db *DB) NextBucketUploadWatches(ctx context.Context, limit int) ([]BucketUploadWatch, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, bucket_id, object_key, issued_at, expires_at, last_seen_modified, last_seen_etag
		FROM storage_bucket_upload_watch ORDER BY last_checked_at, expires_at LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list upload watches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BucketUploadWatch
	var bad []string
	for rows.Next() {
		var (
			w               BucketUploadWatch
			issued, expires int64
			modified, etag  sql.NullString
		)
		if err := rows.Scan(&w.ID, &w.BucketID, &w.Key, &issued, &expires, &modified, &etag); err != nil {
			return nil, fmt.Errorf("store: scan upload watch: %w", err)
		}
		w.IssuedAt, w.ExpiresAt = time.Unix(0, issued).UTC(), time.Unix(0, expires).UTC()
		w.LastSeenETag = etag.String
		if modified.Valid {
			t, err := parseStatusTime(modified.String)
			if err != nil {
				slog.Warn("store: dropping upload watch with an unreadable time", slog.String("watch_id", w.ID), slog.String("error", err.Error()))
				bad = append(bad, w.ID)
				continue
			}
			w.LastSeenModified = &t
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	for _, id := range bad {
		_ = db.DeleteBucketUploadWatch(ctx, id)
	}
	return out, nil
}

// MarkBucketUploadWatchChecked stamps a pass; seen, when set, records the object version that was reported.
func (db *DB) MarkBucketUploadWatchChecked(ctx context.Context, id string, checked time.Time, seenModified *time.Time, seenETag string) error {
	var mod any
	if seenModified != nil {
		mod = statusTime(*seenModified)
	}
	var err error
	if seenModified == nil {
		_, err = db.ExecContext(ctx, `UPDATE storage_bucket_upload_watch SET last_checked_at = ? WHERE id = ?`, checked.UnixNano(), id)
	} else {
		_, err = db.ExecContext(ctx, `UPDATE storage_bucket_upload_watch SET last_checked_at = ?, last_seen_modified = ?, last_seen_etag = ? WHERE id = ?`,
			checked.UnixNano(), mod, seenETag, id)
	}
	if err != nil {
		return fmt.Errorf("store: mark upload watch %q: %w", id, err)
	}
	return nil
}

// DeleteBucketUploadWatch removes one watch row.
func (db *DB) DeleteBucketUploadWatch(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM storage_bucket_upload_watch WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete upload watch %q: %w", id, err)
	}
	return nil
}

// deleteBucketUploadWatchFor drops a deleted bucket's watch rows.
func deleteBucketUploadWatchFor(ctx context.Context, ex bucketWebhookExecer, bucketID string) error {
	if _, err := ex.ExecContext(ctx, `DELETE FROM storage_bucket_upload_watch WHERE bucket_id = ?`, bucketID); err != nil {
		return fmt.Errorf("store: delete bucket %q upload watches: %w", bucketID, err)
	}
	return nil
}
