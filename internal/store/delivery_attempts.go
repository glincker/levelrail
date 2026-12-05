package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// DeliveryAttempt is one finished deploy attempt as delivery metrics read it.
type DeliveryAttempt struct {
	ServiceName string
	CommitSHA   string
	Source      string
	Reason      string
	Succeeded   bool
	StartedAt   time.Time
	FinishedAt  time.Time
	// CommitAt is zero unless a push recorded this commit's time.
	CommitAt time.Time
}

// ListDeliveryAttempts returns the newest finished deploys of the named apps
// started at or after since, at most limit rows, and whether more exist.
// Restarts, starts and stops ship nothing and are left out.
func (db *DB) ListDeliveryAttempts(ctx context.Context, apps []string, since time.Time, limit int) ([]DeliveryAttempt, bool, error) {
	// ref: 7ee51edf3264
	if len(apps) == 0 || limit <= 0 {
		return nil, false, nil
	}
	names, err := json.Marshal(apps)
	if err != nil {
		return nil, false, fmt.Errorf("store: marshal delivery apps: %w", err)
	}
	// Commit time comes from the replayed push request or the applied deploy cursor, else it stays empty.
	rows, err := db.reader().QueryContext(ctx, `
		SELECT d.service_name, d.commit_sha, d.source, d.reason, d.status, d.rollout_state, d.started_at, d.finished_at,
			COALESCE(
				CASE WHEN d.commit_sha <> '' AND json_valid(d.held_request) AND json_extract(d.held_request, '$.commit_sha') = d.commit_sha
					THEN json_extract(d.held_request, '$.commit_at') END,
				(SELECT c.applied_commit_at FROM deploy_cursors c
					WHERE c.service_name = d.service_name AND c.applied_commit = d.commit_sha AND d.commit_sha <> ''),
				'')
		FROM deploy_attempts d
		WHERE d.service_name IN (SELECT value FROM json_each(?))
			AND d.started_at >= ?
			AND d.status IN (?, ?)
			AND d.source NOT IN (?, ?, ?)
			AND d.finished_at IS NOT NULL
		ORDER BY d.started_at DESC, d.id DESC
		LIMIT ?
	`, string(names), since.UTC().Format(time.RFC3339), DeployAttemptStatusSucceeded, DeployAttemptStatusFailed,
		DeployAttemptSourceRestart, DeployAttemptSourceStart, DeployAttemptSourceStop, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("store: list delivery attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DeliveryAttempt
	for rows.Next() {
		var a DeliveryAttempt
		var status, rollout, started, finished, commitAt string
		if err := rows.Scan(&a.ServiceName, &a.CommitSHA, &a.Source, &a.Reason, &status, &rollout, &started, &finished, &commitAt); err != nil {
			return nil, false, fmt.Errorf("store: scan delivery attempt: %w", err)
		}
		if a.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
			return nil, false, fmt.Errorf("store: parse delivery started_at: %w", err)
		}
		if a.FinishedAt, err = time.Parse(time.RFC3339Nano, finished); err != nil {
			return nil, false, fmt.Errorf("store: parse delivery finished_at: %w", err)
		}
		a.Succeeded = status == DeployAttemptStatusSucceeded && rollout != RolloutStateFailed
		// A zero or unreadable commit time means unknown, never a lead time.
		if t, perr := time.Parse(time.RFC3339Nano, commitAt); perr == nil && t.Year() > 1970 {
			a.CommitAt = t
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: iterate delivery attempts: %w", err)
	}
	if len(out) > limit {
		return out[:limit], true, nil
	}
	return out, false, nil
}
