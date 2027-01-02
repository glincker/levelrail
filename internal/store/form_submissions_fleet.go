package store

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// RecentFormSubmission is one submission with the app and form it was sent to.
type RecentFormSubmission struct {
	FormSubmission
	AppName  string
	FormName string
	// Unreadable marks a row that could not be decoded; only AppName and FormName are set.
	Unreadable bool
}

// ListFormSubmissionApps returns the apps that have at least one stored submission.
func (db *DB) ListFormSubmissionApps(ctx context.Context) ([]string, error) {
	// ref: b91a3685061b
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT f.app_name FROM forms f
		WHERE EXISTS (SELECT 1 FROM form_submissions s WHERE s.form_id = f.id) ORDER BY f.app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list form submission apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var app string
		if err := rows.Scan(&app); err != nil {
			return nil, fmt.Errorf("store: list form submission apps: %w", err)
		}
		out = append(out, app)
	}
	return out, rows.Err()
}

// ListRecentFormSubmissions returns the newest submissions of apps across their forms, spam left out.
func (db *DB) ListRecentFormSubmissions(ctx context.Context, apps []string, limit int) ([]RecentFormSubmission, error) {
	if len(apps) == 0 {
		return nil, nil
	}
	args := make([]any, 0, len(apps)+1)
	for _, app := range apps {
		args = append(args, app)
	}
	args = append(args, limit)
	marks := strings.TrimSuffix(strings.Repeat("?,", len(apps)), ",")
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.form_id, s.fields, s.spam, s.spam_reason, s.ip_hash, s.created_at, s.test, f.app_name, f.name
		FROM form_submissions s JOIN forms f ON f.id = s.form_id
		WHERE s.spam = 0 AND f.app_name IN (`+marks+`)
		ORDER BY s.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list recent form submissions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RecentFormSubmission
	for rows.Next() {
		var r RecentFormSubmission
		var scanErr error
		r.FormSubmission, err = scanSubmission(func(dest ...any) error {
			scanErr = rows.Scan(append(dest, &r.AppName, &r.FormName)...)
			return scanErr
		})
		if scanErr != nil {
			return nil, fmt.Errorf("store: list recent form submissions: %w", scanErr)
		}
		if err != nil {
			slog.WarnContext(ctx, "store: skipping unreadable form submission", slog.String("app", r.AppName), slog.String("error", err.Error()))
			r.Unreadable = true
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
