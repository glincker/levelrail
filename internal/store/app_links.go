package store

import (
	"context"
	"errors"
	"fmt"
)

// AppLink is one operator link kept with an app (migrations/3881).
type AppLink struct {
	ID        int64  `json:"id"`
	App       string `json:"app"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	Position  int    `json:"position"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

// ErrAppLinkLimit means the app already holds the most links allowed.
var ErrAppLinkLimit = errors.New("store: app link limit reached")

// ListAppLinks returns the app's links in display order.
func (db *DB) ListAppLinks(ctx context.Context, app string) ([]AppLink, error) {
	// ref: 9b7b2a51255b
	rows, err := db.reader().QueryContext(ctx, `SELECT id, app_name, label, url, position, created_by, created_at FROM app_links WHERE app_name = ? ORDER BY position, id`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list app links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []AppLink{}
	for rows.Next() {
		var l AppLink
		if err := rows.Scan(&l.ID, &l.App, &l.Label, &l.URL, &l.Position, &l.CreatedBy, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan app link: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// AddAppLink appends a link after the app's last one, or returns ErrAppLinkLimit once limit links exist.
func (db *DB) AddAppLink(ctx context.Context, l AppLink, limit int) (AppLink, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO app_links (app_name, label, url, position, created_by, created_at)
		SELECT ?, ?, ?, COALESCE(MAX(position) + 1, 0), ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now') FROM app_links WHERE app_name = ?
		HAVING COUNT(*) < ?`, l.App, l.Label, l.URL, l.CreatedBy, l.App, limit)
	if err != nil {
		return AppLink{}, fmt.Errorf("store: add app link: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return AppLink{}, ErrAppLinkLimit
	}
	id, _ := res.LastInsertId()
	var out AppLink
	if err := db.QueryRowContext(ctx, `SELECT id, app_name, label, url, position, created_by, created_at FROM app_links WHERE id = ?`, id).
		Scan(&out.ID, &out.App, &out.Label, &out.URL, &out.Position, &out.CreatedBy, &out.CreatedAt); err != nil {
		return AppLink{}, fmt.Errorf("store: reload app link: %w", err)
	}
	return out, nil
}

// DeleteAppLink removes one link of the app and reports whether it existed.
func (db *DB) DeleteAppLink(ctx context.Context, app string, id int64) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM app_links WHERE app_name = ? AND id = ?`, app, id)
	if err != nil {
		return false, fmt.Errorf("store: delete app link: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
