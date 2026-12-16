package store

import (
	"context"
	"fmt"
)

// CountUserPreferencesWithPrefix counts the user's saved documents whose key starts with prefix.
func (db *DB) CountUserPreferencesWithPrefix(ctx context.Context, userID, prefix string) (int, error) {
	// ref: 56126c65ae69
	var n int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_preference_docs WHERE user_id = ? AND substr(key, 1, ?) = ?`,
		userID, len(prefix), prefix).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count preferences with prefix %q for %q: %w", prefix, userID, err)
	}
	return n, nil
}
