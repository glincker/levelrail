package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Reasons recorded on attempts that a restart or a lost build left behind.
const (
	DeployReasonInterrupted = "interrupted: the control plane restarted while this deploy was running"
	// DeployErrorInterrupted is the error shown on such an attempt, with the way out.
	DeployErrorInterrupted = DeployReasonInterrupted + "; deploy it again to retry"
	DeployReasonOrphaned   = "orphaned: no build is running for this deploy"
	// DeployReasonConverging marks an attempt that had already written desired
	// state when the process died; the reconciler finishes its rollout.
	DeployReasonConverging = "recovered: the control plane restarted after this deploy cut over; the rollout continues"
)

// Outcomes of RecoverInterruptedDeployAttempts for one attempt.
const (
	RecoveredInterrupted = "interrupted"
	RecoveredConverging  = "converging"
	RecoveredRequeued    = "requeued"
)

// RecoveredDeploy is one attempt RecoverInterruptedDeployAttempts changed.
type RecoveredDeploy struct {
	ID          string
	ServiceName string
	Image       string
	Outcome     string
}

// RecoverInterruptedDeployAttempts settles every attempt a previous process
// left running. Run once at boot before the queue drains: a running row then
// has no owner. Queued attempts are untouched and run again. Safe to repeat.
func (db *DB) RecoverInterruptedDeployAttempts(ctx context.Context, now time.Time) ([]RecoveredDeploy, error) {
	running, err := db.ListRunningDeployAttempts(ctx)
	if err != nil {
		return nil, err
	}
	var out []RecoveredDeploy
	for _, a := range running {
		outcome, moved, err := db.recoverOne(ctx, a, now)
		if err != nil {
			return out, err
		}
		if moved {
			out = append(out, RecoveredDeploy{ID: a.ID, ServiceName: a.ServiceName, Image: a.Image, Outcome: outcome})
		}
	}
	return out, db.dropSettledHeldBuildArgs(ctx)
}

func (db *DB) recoverOne(ctx context.Context, a DeployAttempt, now time.Time) (string, bool, error) {
	kind := heldRequestKind(a.HeldRequest)
	if kind == "git" && a.ReplayDone() {
		moved, err := db.TransitionDeployAttempt(ctx, a.ID, DeployAttemptStatusRunning, DeployAttemptStatusSucceeded, DeployReasonConverging)
		return RecoveredConverging, moved, err
	}
	// A queued manual build was held by no freeze and may have cut over already, so it settles below like a
	// build that never queued instead of running twice.
	if a.HeldRequest != "" && kind != "build" {
		// A released held deploy goes back to held so the releaser replays it.
		moved, err := db.TransitionDeployAttempt(ctx, a.ID, DeployAttemptStatusRunning, DeployAttemptStatusHeld, DeployReasonFrozen+": "+DeployReasonReleaseInterrupted)
		return RecoveredRequeued, moved, err
	}
	if db.attemptCutOver(ctx, a) {
		moved, err := db.TransitionDeployAttempt(ctx, a.ID, DeployAttemptStatusRunning, DeployAttemptStatusSucceeded, DeployReasonConverging)
		return RecoveredConverging, moved, err
	}
	moved, err := db.FinishRunningDeployAttempt(ctx, a.ID, DeployAttemptStatusFailed, now, DeployErrorInterrupted)
	if err != nil || !moved {
		return RecoveredInterrupted, false, err
	}
	return RecoveredInterrupted, true, db.SetDeployAttemptReason(ctx, a.ID, DeployReasonInterrupted)
}

// attemptCutOver reports whether a wrote desired state: failing it then would contradict what the reconciler
// serves. When the last successful deploy already had this image, a match proves nothing, so the answer is no.
func (db *DB) attemptCutOver(ctx context.Context, a DeployAttempt) bool {
	var one int
	return a.Image != "" && db.QueryRowContext(ctx, `
		SELECT 1 FROM desired_services WHERE name = ?1 AND image = ?2
		AND ?2 <> COALESCE((
			SELECT image FROM deploy_attempts WHERE service_name = ?1 AND id <> ?3 AND status = ?4
			ORDER BY started_at DESC, id DESC LIMIT 1), '')
	`, a.ServiceName, a.Image, a.ID, DeployAttemptStatusSucceeded).Scan(&one) == nil
}

// heldRequestKind returns the replay kind of a held request, "" when there is none or it is unreadable.
func heldRequestKind(held string) string {
	var req struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal([]byte(held), &req) != nil {
		return ""
	}
	return req.Kind
}

// ReplayDone reports whether an earlier replay of a returned with every service deployed. Desired state cannot tell:
// it is written before the deploy's own follow-up saves, so a run cut off in between must replay.
func (a DeployAttempt) ReplayDone() bool {
	var held struct {
		Done bool `json:"replay_done"`
	}
	return json.Unmarshal([]byte(a.HeldRequest), &held) == nil && held.Done
}

// CancelOrphanedDeployAttempt finishes a running attempt no build owns as
// canceled with the orphaned reason. Reports whether it moved.
func (db *DB) CancelOrphanedDeployAttempt(ctx context.Context, id, by string, now time.Time) (bool, error) {
	defer db.noteChange(ChangeDeploys)
	res, err := db.ExecContext(ctx, `
		UPDATE deploy_attempts SET status = ?, reason = ?, canceled_by = ?, finished_at = ?, `+dropHeldVariables+`
		WHERE id = ? AND status = ?
	`, DeployAttemptStatusCanceled, secretmask.Mask(DeployReasonOrphaned), secretmask.Mask(by), now.UTC().Format(time.RFC3339Nano), id, DeployAttemptStatusRunning)
	if err != nil {
		return false, fmt.Errorf("store: cancel orphaned deploy attempt %q: %w", id, err)
	}
	return movedRows(res, nil, "cancel orphaned deploy attempt", id)
}
