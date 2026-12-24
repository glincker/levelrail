package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrGitPushRemoteNotFound means the app has no git push remote.
var ErrGitPushRemoteNotFound = errors.New("store: git push remote not found")

// GitPushRemote is an app's git push deploy remote. TokenHash is the SHA-256 of
// the push token; the token itself is never stored.
type GitPushRemote struct {
	ServiceName    string
	TokenHash      string
	Branch         string
	CreatedAt      time.Time
	RotatedAt      time.Time
	LastPushAt     time.Time
	LastPushCommit string
	LastPushResult string
}

func parseOptionalTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// gitPushRemoteTables hold the remotes: one for apps with their own service row, one for compose apps.
// A name is only ever in one of them.
var gitPushRemoteTables = []struct{ name, key string }{
	{"git_push_remotes", "service_name"},
	{"compose_git_push_remotes", "app_id"},
}

// execGitPushRemote runs query on both tables and returns how many rows it changed.
// The verbs in query are the table and its key column.
func (db *DB) execGitPushRemote(ctx context.Context, query string, args ...any) (int64, error) {
	var total int64
	for _, t := range gitPushRemoteTables {
		//nolint:gosec // table and key are constants from this file, values are bound
		res, err := db.ExecContext(ctx, fmt.Sprintf(query, t.name, t.key), args...)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}

// GetGitPushRemote loads the remote for an app.
func (db *DB) GetGitPushRemote(ctx context.Context, name string) (*GitPushRemote, error) {
	var g GitPushRemote
	var created, rotated, lastAt string
	err := db.QueryRowContext(ctx, `
		SELECT service_name, token_hash, branch, created_at, rotated_at, last_push_at, last_push_commit, last_push_result
		FROM git_push_remotes WHERE service_name = ?
		UNION ALL
		SELECT app_id, token_hash, branch, created_at, rotated_at, last_push_at, last_push_commit, last_push_result
		FROM compose_git_push_remotes WHERE app_id = ?`, name, name).
		Scan(&g.ServiceName, &g.TokenHash, &g.Branch, &created, &rotated, &lastAt, &g.LastPushCommit, &g.LastPushResult)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGitPushRemoteNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get git push remote for %q: %w", name, err)
	}
	g.CreatedAt, g.RotatedAt, g.LastPushAt = parseOptionalTime(created), parseOptionalTime(rotated), parseOptionalTime(lastAt)
	return &g, nil
}

// SaveGitPushRemoteToken creates the remote or replaces its token hash,
// keeping the branch and push history on a rotation. A name with no service row
// of its own is a compose app; an unknown one fails on the foreign key.
func (db *DB) SaveGitPushRemoteToken(ctx context.Context, name, tokenHash, defaultBranch string, now time.Time) error {
	ts := formatOptionalTime(now)
	var single bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM desired_services WHERE name = ?)`, name).Scan(&single); err != nil {
		return fmt.Errorf("store: save git push remote for %q: %w", name, err)
	}
	table := gitPushRemoteTables[1]
	if single {
		table = gitPushRemoteTables[0]
	}
	//nolint:gosec // table and key are constants from this file, values are bound
	_, err := db.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO %[1]s (%[2]s, token_hash, branch, created_at, rotated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(%[2]s) DO UPDATE SET token_hash = excluded.token_hash, rotated_at = excluded.rotated_at`, table.name, table.key),
		name, tokenHash, defaultBranch, ts, ts)
	if err != nil {
		return fmt.Errorf("store: save git push remote for %q: %w", name, err)
	}
	return nil
}

// SetGitPushRemoteBranch changes the branch that deploys.
func (db *DB) SetGitPushRemoteBranch(ctx context.Context, name, branch string) error {
	n, err := db.execGitPushRemote(ctx, `UPDATE %s SET branch = ? WHERE %s = ?`, branch, name)
	if err != nil {
		return fmt.Errorf("store: set git push branch for %q: %w", name, err)
	}
	if n == 0 {
		return ErrGitPushRemoteNotFound
	}
	return nil
}

// RecordGitPush stores the outcome of the latest push.
func (db *DB) RecordGitPush(ctx context.Context, name, commit, result string, at time.Time) error {
	_, err := db.execGitPushRemote(ctx, `
		UPDATE %s SET last_push_at = ?, last_push_commit = ?, last_push_result = ? WHERE %s = ?`,
		formatOptionalTime(at), commit, result, name)
	if err != nil {
		return fmt.Errorf("store: record git push for %q: %w", name, err)
	}
	return nil
}

// DeleteGitPushRemote removes the remote, which revokes its token.
func (db *DB) DeleteGitPushRemote(ctx context.Context, name string) error {
	if _, err := db.execGitPushRemote(ctx, `DELETE FROM %s WHERE %s = ?`, name); err != nil {
		return fmt.Errorf("store: delete git push remote for %q: %w", name, err)
	}
	return nil
}
