package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrBuildHookRequestNotFound is returned when a hook has no such recorded request.
var ErrBuildHookRequestNotFound = errors.New("store: build hook request not found")

// Outcomes of a recorded deploy hook call.
const (
	BuildHookRequestAccepted = "accepted"
	BuildHookRequestRefused  = "refused"
)

// BuildHookRequest is one recorded call of a deploy hook (migrations/4780_build_hook_requests.sql).
type BuildHookRequest struct {
	ID          string
	HookID      string
	ServiceName string
	ReceivedAt  time.Time
	Outcome     string
	// Reason says why a refused call was refused.
	Reason string
	// Result is the deploy outcome of an accepted call.
	Result string
	Ref    string
	SHA    string
	// ReplayOf names the request this one ran again.
	ReplayOf string
}

const buildHookRequestColumns = `id, hook_id, service_name, received_at, outcome, reason, result, ref, sha, replay_of`

func scanBuildHookRequest(s buildHookScanner) (BuildHookRequest, error) {
	var r BuildHookRequest
	var received string
	if err := s.Scan(&r.ID, &r.HookID, &r.ServiceName, &received, &r.Outcome, &r.Reason, &r.Result, &r.Ref, &r.SHA, &r.ReplayOf); err != nil {
		return BuildHookRequest{}, err
	}
	var err error
	if r.ReceivedAt, err = time.Parse(time.RFC3339, received); err != nil {
		return BuildHookRequest{}, fmt.Errorf("parse received_at: %w", err)
	}
	return r, nil
}

// RecordBuildHookRequest inserts r and drops the hook's oldest rows beyond keep.
func (db *DB) RecordBuildHookRequest(ctx context.Context, r BuildHookRequest, keep int) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO build_hook_requests (`+buildHookRequestColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.HookID, r.ServiceName, r.ReceivedAt.UTC().Format(time.RFC3339), r.Outcome, r.Reason, r.Result, r.Ref, r.SHA, r.ReplayOf); err != nil {
		return fmt.Errorf("store: record build hook request for %q: %w", r.HookID, err)
	}
	if _, err := db.ExecContext(ctx, `
		DELETE FROM build_hook_requests WHERE hook_id = ? AND id NOT IN (
			SELECT id FROM build_hook_requests WHERE hook_id = ? ORDER BY received_at DESC, rowid DESC LIMIT ?)
	`, r.HookID, r.HookID, keep); err != nil {
		return fmt.Errorf("store: prune build hook requests for %q: %w", r.HookID, err)
	}
	return nil
}

// SetBuildHookRequestOutcome stores what an accepted request built and how it ended.
func (db *DB) SetBuildHookRequestOutcome(ctx context.Context, id, ref, sha, result string) error {
	if _, err := db.ExecContext(ctx, `UPDATE build_hook_requests SET ref = ?, sha = ?, result = ? WHERE id = ?`, ref, sha, result, id); err != nil {
		return fmt.Errorf("store: set build hook request outcome %q: %w", id, err)
	}
	return nil
}

// ListBuildHookRequests returns hookID's recorded requests, newest first.
func (db *DB) ListBuildHookRequests(ctx context.Context, hookID string) ([]BuildHookRequest, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+buildHookRequestColumns+` FROM build_hook_requests WHERE hook_id = ? ORDER BY received_at DESC, rowid DESC`, hookID)
	if err != nil {
		return nil, fmt.Errorf("store: list build hook requests for %q: %w", hookID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []BuildHookRequest
	for rows.Next() {
		r, err := scanBuildHookRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan build hook request: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list build hook requests for %q: %w", hookID, err)
	}
	return out, nil
}

// GetBuildHookRequest returns one request of hookID, or ErrBuildHookRequestNotFound.
func (db *DB) GetBuildHookRequest(ctx context.Context, hookID, id string) (BuildHookRequest, error) {
	r, err := scanBuildHookRequest(db.QueryRowContext(ctx, `SELECT `+buildHookRequestColumns+` FROM build_hook_requests WHERE id = ? AND hook_id = ?`, id, hookID))
	if errors.Is(err, sql.ErrNoRows) {
		return BuildHookRequest{}, ErrBuildHookRequestNotFound
	}
	if err != nil {
		return BuildHookRequest{}, fmt.Errorf("store: get build hook request %q: %w", id, err)
	}
	return r, nil
}
