package store

import (
	"context"
	"fmt"
	"time"
)

// GrowthSample is the size of one table, or one index when IndexName is set.
type GrowthSample struct {
	Schema    string
	Table     string
	IndexName string
	SizeBytes int64
}

// GrowthPoint is one stored size reading with its pass time.
type GrowthPoint struct {
	SampledAt time.Time
	Schema    string
	Table     string
	IndexName string
	SizeBytes int64
}

// SaveGrowthPass stores one sample pass in a single transaction.
func (db *DB) SaveGrowthPass(ctx context.Context, database string, at time.Time, rows []GrowthSample) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save growth pass for %q: %w", database, err)
	}
	defer func() { _ = tx.Rollback() }()
	ts := at.UTC().Format(time.RFC3339)
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO db_growth_samples (database_name, sampled_at, schema_name, table_name, index_name, size_bytes) VALUES (?, ?, ?, ?, ?, ?)`,
			database, ts, r.Schema, r.Table, r.IndexName, r.SizeBytes); err != nil {
			return fmt.Errorf("store: save growth pass for %q: %w", database, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save growth pass for %q: %w", database, err)
	}
	return nil
}

// ListGrowth returns the newest maxPasses sample passes at or after since, oldest first.
func (db *DB) ListGrowth(ctx context.Context, database string, since time.Time, maxPasses int) ([]GrowthPoint, error) {
	from := since.UTC().Format(time.RFC3339)
	rows, err := db.QueryContext(ctx, `SELECT sampled_at, schema_name, table_name, index_name, size_bytes FROM db_growth_samples
		WHERE database_name = ? AND sampled_at IN (SELECT DISTINCT sampled_at FROM db_growth_samples WHERE database_name = ? AND sampled_at >= ? ORDER BY sampled_at DESC LIMIT ?)
		ORDER BY sampled_at, schema_name, table_name, index_name`,
		database, database, from, maxPasses)
	if err != nil {
		return nil, fmt.Errorf("store: list growth for %q: %w", database, err)
	}
	defer func() { _ = rows.Close() }()
	var out []GrowthPoint
	for rows.Next() {
		var p GrowthPoint
		var at string
		if err := rows.Scan(&at, &p.Schema, &p.Table, &p.IndexName, &p.SizeBytes); err != nil {
			return nil, fmt.Errorf("store: list growth for %q: %w", database, err)
		}
		if p.SampledAt, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, fmt.Errorf("store: list growth for %q: %w", database, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PruneGrowth deletes readings older than before and returns how many went.
func (db *DB) PruneGrowth(ctx context.Context, before time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM db_growth_samples WHERE sampled_at < ?`, before.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, fmt.Errorf("store: prune growth: %w", err)
	}
	return res.RowsAffected()
}

// NewestGrowthAt is the time of the newest stored sample, false when there is none.
func (db *DB) NewestGrowthAt(ctx context.Context) (time.Time, bool, error) {
	var at *string
	if err := db.QueryRowContext(ctx, `SELECT MAX(sampled_at) FROM db_growth_samples`).Scan(&at); err != nil {
		return time.Time{}, false, fmt.Errorf("store: newest growth sample: %w", err)
	}
	if at == nil {
		return time.Time{}, false, nil
	}
	t, err := time.Parse(time.RFC3339, *at)
	return t, err == nil, err
}
