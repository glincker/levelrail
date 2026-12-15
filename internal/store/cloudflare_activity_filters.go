package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrCloudflareActivityFilterNotFound means the user has no saved filter with that id.
	ErrCloudflareActivityFilterNotFound = errors.New("store: cloudflare activity filter not found")
	// ErrCloudflareActivityFilterLimit means the user already holds the most filters allowed.
	ErrCloudflareActivityFilterLimit = errors.New("store: cloudflare activity filter limit reached")
)

// CloudflareActivityFilterRow is one saved filter; Query is the JSON the web replays.
type CloudflareActivityFilterRow struct {
	ID        string
	UserID    string
	Name      string
	Query     string
	CreatedAt time.Time
}

// CreateCloudflareActivityFilter saves a filter unless the user is already at limit. The count and
// insert share one statement so two racing saves cannot both slip under the cap.
func (db *DB) CreateCloudflareActivityFilter(ctx context.Context, f CloudflareActivityFilterRow, limit int) error {
	// ref: 915455fe559b
	// ref: 0f6b1c2a9d34
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	res, err := db.ExecContext(ctx, `INSERT INTO cloudflare_activity_filters (id, user_id, name, query, created_at)
		SELECT ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM cloudflare_activity_filters WHERE user_id = ?) < ?`,
		f.ID, f.UserID, f.Name, f.Query, formatTime(f.CreatedAt), f.UserID, limit)
	if err != nil {
		return fmt.Errorf("store: create cloudflare activity filter: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCloudflareActivityFilterLimit
	}
	return nil
}

// ListCloudflareActivityFilters returns the user's filters, oldest first.
func (db *DB) ListCloudflareActivityFilters(ctx context.Context, userID string) ([]CloudflareActivityFilterRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, user_id, name, query, created_at FROM cloudflare_activity_filters WHERE user_id = ? ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare activity filters: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []CloudflareActivityFilterRow{}
	for rows.Next() {
		var f CloudflareActivityFilterRow
		var at string
		if err := rows.Scan(&f.ID, &f.UserID, &f.Name, &f.Query, &at); err != nil {
			return nil, fmt.Errorf("store: scan cloudflare activity filter: %w", err)
		}
		f.CreatedAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteCloudflareActivityFilter removes one of the user's own filters; another user's id is not found.
func (db *DB) DeleteCloudflareActivityFilter(ctx context.Context, userID, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM cloudflare_activity_filters WHERE user_id = ? AND id = ?`, userID, id)
	if err != nil {
		return fmt.Errorf("store: delete cloudflare activity filter: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrCloudflareActivityFilterNotFound
	}
	return nil
}
