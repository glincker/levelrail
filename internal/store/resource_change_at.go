package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LatestResourceChangeAt is when kind/name last changed; ok is false with no recorded change.
func (db *DB) LatestResourceChangeAt(ctx context.Context, kind, name string) (time.Time, bool, error) {
	// ref: 669695d6492f
	var at string
	err := db.QueryRowContext(ctx, `
		SELECT at FROM resource_changes WHERE kind = ? AND name = ? ORDER BY version DESC LIMIT 1
	`, kind, name).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: latest change of %s/%s: %w", kind, name, err)
	}
	t, err := time.Parse(resourceTimeLayout, at)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: latest change of %s/%s: parse %q: %w", kind, name, at, err)
	}
	return t, true, nil
}
