package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Batch reads for the users list, so it costs a fixed number of queries.

// ListOAuthProvidersByUser returns each user's linked providers, oldest first.
func (db *DB) ListOAuthProvidersByUser(ctx context.Context) (map[string][]string, error) {
	// ref: 909c2bf7234a
	out := map[string][]string{}
	err := db.scanEach(ctx, `SELECT user_id, provider FROM user_oauth_identities ORDER BY created_at`, func(rows *sql.Rows) error {
		var userID, provider string
		if err := rows.Scan(&userID, &provider); err != nil {
			return err
		}
		out[userID] = append(out[userID], provider)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list oauth providers: %w", err)
	}
	return out, nil
}

// ListUserRoleIDs returns the stored role id of every user that has one.
func (db *DB) ListUserRoleIDs(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := db.scanEach(ctx, `SELECT id, role_id FROM users WHERE role_id IS NOT NULL AND role_id != ''`, func(rows *sql.Rows) error {
		var userID, roleID string
		if err := rows.Scan(&userID, &roleID); err != nil {
			return err
		}
		out[userID] = roleID
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list user role ids: %w", err)
	}
	return out, nil
}

// ListActiveRoleGrantEnds returns when each user's active temporary grant ends.
func (db *DB) ListActiveRoleGrantEnds(ctx context.Context) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	err := db.scanEach(ctx, `SELECT user_id, expires_at FROM role_grants WHERE ended_at IS NULL`, func(rows *sql.Rows) error {
		var userID, exp string
		if err := rows.Scan(&userID, &exp); err != nil {
			return err
		}
		out[userID], _ = time.Parse(roleGrantTime, exp)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("store: list active role grants: %w", err)
	}
	return out, nil
}
