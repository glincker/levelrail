package telemetry

import (
	"context"
	"fmt"
	"time"
)

// PruneMetrics deletes the named metrics older than before, raw and rolled up, for series
// that are kept for less time than the general tiers.
func (db *DB) PruneMetrics(ctx context.Context, before time.Time, metrics ...string) error {
	// ref: 71cf791acc24
	for _, metric := range metrics {
		for _, query := range []string{
			`DELETE FROM metric_samples WHERE metric = ? AND ts < ?`,
			`DELETE FROM metric_rollups WHERE metric = ? AND ts < ?`,
		} {
			if _, err := db.ExecContext(ctx, query, metric, before.Unix()); err != nil {
				return fmt.Errorf("telemetry: prune %s: %w", metric, err)
			}
		}
	}
	return nil
}
