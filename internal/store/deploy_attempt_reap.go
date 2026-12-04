package store

import (
	"context"
	"time"
)

// DeployReasonStalled marks an attempt that outlived its build timeout and rollout allowance.
const DeployReasonStalled = "stalled: the deploy ran past its build timeout and rollout allowance; check the deploy log, then deploy again"

// ReapDeployAttempt settles a running attempt that will never finish on its own. One that already
// cut over succeeds, the rest fail with reason. Reports the outcome and whether the row moved.
func (db *DB) ReapDeployAttempt(ctx context.Context, a DeployAttempt, reason string, now time.Time) (string, bool, error) {
	// ref: ae383f4f1e3b
	var one int
	if a.Image != "" && db.QueryRowContext(ctx, `SELECT 1 FROM desired_services WHERE name = ? AND image = ?`, a.ServiceName, a.Image).Scan(&one) == nil {
		moved, err := db.TransitionDeployAttempt(ctx, a.ID, DeployAttemptStatusRunning, DeployAttemptStatusSucceeded, "recovered: "+reason+"; the new release was already saved")
		return RecoveredConverging, moved, err
	}
	moved, err := db.FinishRunningDeployAttempt(ctx, a.ID, DeployAttemptStatusFailed, now, reason)
	if err != nil || !moved {
		return RecoveredInterrupted, false, err
	}
	return RecoveredInterrupted, true, db.SetDeployAttemptReason(ctx, a.ID, reason)
}
