package store

import (
	"context"
	"database/sql"
	"errors"
)

// RolloutObserver is told when a deploy attempt starts serving or fails its rollout.
// It runs on the reconcile path, so it must return quickly.
type RolloutObserver func(ctx context.Context, attemptID string)

// SetRolloutObserver installs obs; nil removes it.
func (db *DB) SetRolloutObserver(obs RolloutObserver) {
	// ref: e9ee89eccabf
	if obs == nil {
		db.rolloutObs.Store(nil)
		return
	}
	db.rolloutObs.Store(&obs)
}

func (db *DB) notifyRollout(ctx context.Context, id string) {
	if p := db.rolloutObs.Load(); p != nil && id != "" {
		(*p)(ctx, id)
	}
}

// firstAnnounce records id and reports whether it was new in this process.
func (db *DB) firstAnnounce(id string) bool {
	_, seen := db.announced.LoadOrStore(id, struct{}{})
	return !seen
}

// startServing moves one never-served attempt (state empty or mismatch) to
// serving and returns its id, "" when nothing changed.
func (db *DB) startServing(ctx context.Context, where string, args ...any) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, `UPDATE deploy_attempts SET rollout_state = ? WHERE id = `+where+`
		AND rollout_state IN ('', ?) RETURNING id`, append(append([]any{RolloutStateServing}, args...), RolloutStateMismatch)...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}
