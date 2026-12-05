package store

import (
	"context"
	"fmt"
)

// GitPushDecision is why one push did or did not rebuild an app.
type GitPushDecision struct {
	ServiceName string
	CommitSHA   string
	Ref         string
	Rebuild     bool
	Code        string
	Reason      string
	CreatedAt   string
}

// SetGitSourceDependencyFilter toggles dependency aware push filtering; it
// returns ErrGitSourceNotFound if no source is connected.
func (db *DB) SetGitSourceDependencyFilter(ctx context.Context, serviceName string, enabled bool) error {
	// ref: 798376735d44
	return db.setGitSourceBoolColumn(ctx, "dependency_filter", serviceName, enabled)
}

// SaveGitPushDecision records d and keeps only the newest keep rows of the app.
func (db *DB) SaveGitPushDecision(ctx context.Context, d GitPushDecision, keep int) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO git_push_decisions (service_name, commit_sha, ref, rebuild, code, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
	`, d.ServiceName, d.CommitSHA, d.Ref, boolInt(d.Rebuild), d.Code, d.Reason); err != nil {
		return fmt.Errorf("store: save push decision for %q: %w", d.ServiceName, err)
	}
	if _, err := db.ExecContext(ctx, `
		DELETE FROM git_push_decisions WHERE service_name = ? AND id NOT IN
		(SELECT id FROM git_push_decisions WHERE service_name = ? ORDER BY id DESC LIMIT ?)
	`, d.ServiceName, d.ServiceName, keep); err != nil {
		return fmt.Errorf("store: prune push decisions for %q: %w", d.ServiceName, err)
	}
	return nil
}

// ListGitPushDecisions returns the app's recorded decisions, newest first.
func (db *DB) ListGitPushDecisions(ctx context.Context, serviceName string, limit int) ([]GitPushDecision, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, commit_sha, ref, rebuild, code, reason, created_at
		FROM git_push_decisions WHERE service_name = ? ORDER BY id DESC LIMIT ?
	`, serviceName, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list push decisions for %q: %w", serviceName, err)
	}
	defer func() { _ = rows.Close() }()
	out := []GitPushDecision{}
	for rows.Next() {
		var d GitPushDecision
		var rebuild int
		if err := rows.Scan(&d.ServiceName, &d.CommitSHA, &d.Ref, &rebuild, &d.Code, &d.Reason, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: list push decisions for %q: scan: %w", serviceName, err)
		}
		d.Rebuild = rebuild != 0
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list push decisions for %q: %w", serviceName, err)
	}
	return out, nil
}
