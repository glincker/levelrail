package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ShippedComment is one app's opt in; a row present means comments are on.
type ShippedComment struct {
	AppName      string
	LastDeployID string
	// LastNumbers are the threads told about the live release, told again on rollback.
	LastNumbers []int
}

// SaveShippedComment turns comments on or records what was last announced.
func (db *DB) SaveShippedComment(ctx context.Context, c ShippedComment) error {
	// ref: 36d1541302e8
	b, err := json.Marshal(c.LastNumbers)
	if err != nil {
		return fmt.Errorf("store: marshal shipped numbers: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO shipped_comments (app_name, last_deploy_id, last_numbers) VALUES (?,?,?)
		ON CONFLICT(app_name) DO UPDATE SET last_deploy_id = excluded.last_deploy_id, last_numbers = excluded.last_numbers`,
		c.AppName, c.LastDeployID, string(b)); err != nil {
		return fmt.Errorf("store: save shipped comment: %w", err)
	}
	return nil
}

// GetShippedComment returns nil when comments are off for app.
func (db *DB) GetShippedComment(ctx context.Context, app string) (*ShippedComment, error) {
	c := ShippedComment{AppName: app}
	var numbers string
	err := db.QueryRowContext(ctx, `SELECT last_deploy_id, last_numbers FROM shipped_comments WHERE app_name = ?`, app).Scan(&c.LastDeployID, &numbers)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get shipped comment: %w", err)
	}
	if err := json.Unmarshal([]byte(numbers), &c.LastNumbers); err != nil {
		return nil, fmt.Errorf("store: decode shipped numbers: %w", err)
	}
	return &c, nil
}

// ListShippedCommentApps returns the apps with comments on.
func (db *DB) ListShippedCommentApps(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name FROM shipped_comments ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list shipped comment apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("store: scan shipped comment app: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteShippedComment turns comments off.
func (db *DB) DeleteShippedComment(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM shipped_comments WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete shipped comment: %w", err)
	}
	return nil
}
