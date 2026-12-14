package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// BucketLifecycleRule expires objects under Prefix once they are ExpireAfterDays old. The Last fields
// describe the most recent sweep of this rule.
type BucketLifecycleRule struct {
	ID              string
	Prefix          string
	ExpireAfterDays int
	Enabled         bool
	LastDeleted     int64
	LastError       string
	LastRanAt       *time.Time
}

// ListBucketLifecycleRules returns a bucket's rules in the order they were saved.
func (db *DB) ListBucketLifecycleRules(ctx context.Context, bucketID string) ([]BucketLifecycleRule, error) {
	// ref: 67f0b3ac90fe
	rows, err := db.QueryContext(ctx, `SELECT id, prefix, expire_after_days, enabled, last_deleted, last_error, last_ran_at
		FROM bucket_lifecycle_rules WHERE bucket_id = ? ORDER BY position`, bucketID)
	if err != nil {
		return nil, fmt.Errorf("store: list bucket lifecycle rules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BucketLifecycleRule
	for rows.Next() {
		var (
			r       BucketLifecycleRule
			enabled int
			ran     sql.NullString
		)
		if err := rows.Scan(&r.ID, &r.Prefix, &r.ExpireAfterDays, &enabled, &r.LastDeleted, &r.LastError, &ran); err != nil {
			return nil, fmt.Errorf("store: scan bucket lifecycle rule: %w", err)
		}
		r.Enabled = enabled == 1
		if ran.Valid {
			if t, err := parseStatusTime(ran.String); err == nil {
				r.LastRanAt = &t
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReplaceBucketLifecycleRules swaps the whole list. A rule that keeps its id and its prefix and age
// keeps its last-run record; an edited rule starts clean.
func (db *DB) ReplaceBucketLifecycleRules(ctx context.Context, bucketID string, rules []BucketLifecycleRule) error {
	old, err := db.ListBucketLifecycleRules(ctx, bucketID)
	if err != nil {
		return err
	}
	prev := make(map[string]BucketLifecycleRule, len(old))
	for _, r := range old {
		prev[r.ID] = r
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: replace bucket lifecycle rules: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM bucket_lifecycle_rules WHERE bucket_id = ?`, bucketID); err != nil {
		return fmt.Errorf("store: clear bucket lifecycle rules: %w", err)
	}
	for i, r := range rules {
		var deleted int64
		var lastErr string
		var ran any
		if p, ok := prev[r.ID]; ok && p.Prefix == r.Prefix && p.ExpireAfterDays == r.ExpireAfterDays {
			deleted, lastErr = p.LastDeleted, p.LastError
			if p.LastRanAt != nil {
				ran = p.LastRanAt.UTC().Format(time.RFC3339Nano)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bucket_lifecycle_rules
			(bucket_id, id, position, prefix, expire_after_days, enabled, last_deleted, last_error, last_ran_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			bucketID, r.ID, i, r.Prefix, r.ExpireAfterDays, boolInt(r.Enabled), deleted, lastErr, ran); err != nil {
			return fmt.Errorf("store: insert bucket lifecycle rule: %w", err)
		}
	}
	return tx.Commit()
}

// RecordBucketLifecycleRun stores the outcome of one sweep of one rule.
func (db *DB) RecordBucketLifecycleRun(ctx context.Context, bucketID, ruleID string, deleted int64, runErr string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE bucket_lifecycle_rules SET last_deleted = ?, last_error = ?, last_ran_at = ?
		WHERE bucket_id = ? AND id = ?`, deleted, runErr, at.UTC().Format(time.RFC3339Nano), bucketID, ruleID)
	if err != nil {
		return fmt.Errorf("store: record bucket lifecycle run: %w", err)
	}
	return nil
}
