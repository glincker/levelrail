package store

import (
	"context"
	"fmt"
	"time"
)

// FollowApp records that userID follows app; following twice is a no-op.
func (db *DB) FollowApp(ctx context.Context, userID, app string) error {
	// ref: c62f0f57bc51
	_, err := db.ExecContext(ctx, `INSERT INTO app_follows (user_id, app_name, created_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id, app_name) DO NOTHING`, userID, app, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: follow app %q: %w", app, err)
	}
	return nil
}

// UnfollowApp drops the follow; a missing one is not an error.
func (db *DB) UnfollowApp(ctx context.Context, userID, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_follows WHERE user_id = ? AND app_name = ?`, userID, app); err != nil {
		return fmt.Errorf("store: unfollow app %q: %w", app, err)
	}
	return nil
}

// ForgetAppFollows drops every follow of a deleted app.
func (db *DB) ForgetAppFollows(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_follows WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: forget follows of %q: %w", app, err)
	}
	return nil
}

// ListFollowedApps returns the names userID follows, sorted.
func (db *DB) ListFollowedApps(ctx context.Context, userID string) ([]string, error) {
	return db.followColumn(ctx, `SELECT app_name FROM app_follows WHERE user_id = ? ORDER BY app_name`, userID)
}

// AppFollowerIDs returns the accounts following app.
func (db *DB) AppFollowerIDs(ctx context.Context, app string) ([]string, error) {
	return db.followColumn(ctx, `SELECT user_id FROM app_follows WHERE app_name = ? ORDER BY user_id`, app)
}

func (db *DB) followColumn(ctx context.Context, query, arg string) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("store: list app follows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("store: scan app follow: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate app follows: %w", err)
	}
	return out, nil
}
