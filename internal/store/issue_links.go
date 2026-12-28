package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Kinds of thing an issue can be opened from.
const (
	IssueLinkError      = "error"
	IssueLinkActionItem = "action_item"
)

// ErrIssueLinkNotFound means no issue was opened for the thing yet.
var ErrIssueLinkNotFound = errors.New("store: issue link not found")

// IssueLink is one repository issue opened from an error group or action item.
type IssueLink struct {
	Kind      string
	AppName   string
	Ref       string
	Number    int
	URL       string
	CreatedBy string
	CreatedAt time.Time
}

// SaveIssueLink records an opened issue. A second save for the same thing keeps the first.
func (db *DB) SaveIssueLink(ctx context.Context, l IssueLink) error {
	// ref: 291072daeae0
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO issue_links (kind, app_name, ref, number, url, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		l.Kind, l.AppName, l.Ref, l.Number, l.URL, l.CreatedBy, l.CreatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: save issue link for %q: %w", l.AppName, err)
	}
	return nil
}

// GetIssueLink reads one link.
func (db *DB) GetIssueLink(ctx context.Context, kind, app, ref string) (IssueLink, error) {
	l := IssueLink{Kind: kind, AppName: app, Ref: ref}
	var at string
	err := db.QueryRowContext(ctx, `SELECT number, url, created_by, created_at FROM issue_links WHERE kind = ? AND app_name = ? AND ref = ?`, kind, app, ref).
		Scan(&l.Number, &l.URL, &l.CreatedBy, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrIssueLinkNotFound
	}
	if err != nil {
		return l, fmt.Errorf("store: get issue link for %q: %w", app, err)
	}
	l.CreatedAt, _ = time.Parse(time.RFC3339, at)
	return l, nil
}

// ListIssueLinks returns an app's links of one kind, newest first.
func (db *DB) ListIssueLinks(ctx context.Context, kind, app string) ([]IssueLink, error) {
	rows, err := db.QueryContext(ctx, `SELECT ref, number, url, created_by, created_at FROM issue_links WHERE kind = ? AND app_name = ? ORDER BY created_at DESC`, kind, app)
	if err != nil {
		return nil, fmt.Errorf("store: list issue links for %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	out := []IssueLink{}
	for rows.Next() {
		l := IssueLink{Kind: kind, AppName: app}
		var at string
		if err := rows.Scan(&l.Ref, &l.Number, &l.URL, &l.CreatedBy, &at); err != nil {
			return nil, fmt.Errorf("store: scan issue link for %q: %w", app, err)
		}
		l.CreatedAt, _ = time.Parse(time.RFC3339, at)
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list issue links for %q: %w", app, err)
	}
	return out, nil
}
