package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// CommitterNotifyEnabled reports whether app mails the pusher of a failed deploy.
func (db *DB) CommitterNotifyEnabled(ctx context.Context, app string) (bool, error) {
	// ref: b334ba4cd4a0
	var on int
	err := db.QueryRowContext(ctx, `SELECT enabled FROM committer_notify WHERE app_name = ?`, app).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: read committer notify of %q: %w", app, err)
	}
	return on == 1, nil
}

// SetCommitterNotify turns the mail on or off. Turning it off forgets the stored author.
func (db *DB) SetCommitterNotify(ctx context.Context, app string, on bool) error {
	query := `INSERT INTO committer_notify (app_name, enabled) VALUES (?, 1) ON CONFLICT (app_name) DO UPDATE SET enabled = 1`
	if !on {
		query = `DELETE FROM committer_notify WHERE app_name = ?`
	}
	if _, err := db.ExecContext(ctx, query, app); err != nil {
		return fmt.Errorf("store: set committer notify of %q: %w", app, err)
	}
	return nil
}

// RecordCommitAuthor keeps the pushed head commit's author for an opted-in app only.
func (db *DB) RecordCommitAuthor(ctx context.Context, app, sha, email string) error {
	_, err := db.ExecContext(ctx, `UPDATE committer_notify SET commit_sha = ?, author_email = ? WHERE app_name = ? AND enabled = 1`, sha, email, app)
	if err != nil {
		return fmt.Errorf("store: record commit author of %q: %w", app, err)
	}
	return nil
}

// ClaimCommitterNotice returns the author to mail for this failed attempt, once.
func (db *DB) ClaimCommitterNotice(ctx context.Context, app, sha, attemptID string) (string, bool, error) {
	var email string
	err := db.QueryRowContext(ctx, `UPDATE committer_notify SET notified_attempt = ?
		WHERE app_name = ? AND enabled = 1 AND commit_sha = ? AND author_email != '' AND notified_attempt != ?
		RETURNING author_email`, attemptID, app, sha, attemptID).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: claim committer notice of %q: %w", app, err)
	}
	return email, true, nil
}
