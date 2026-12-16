package store

import "context"

// RolloutObserver is told when a deploy attempt starts serving or fails its rollout.
// It runs on the reconcile path, so it must return quickly.
type RolloutObserver func(ctx context.Context, attemptID string)

// SetRolloutObserver installs obs; nil removes it.
func (db *DB) SetRolloutObserver(obs RolloutObserver) {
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

// rolloutStateOf reads one attempt's rollout state, "" when unknown.
func (db *DB) rolloutStateOf(ctx context.Context, id string) string {
	var state string
	if err := db.QueryRowContext(ctx, `SELECT rollout_state FROM deploy_attempts WHERE id = ?`, id).Scan(&state); err != nil {
		return ""
	}
	return state
}
