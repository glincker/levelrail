package deploy

import (
	"context"
	"errors"
	"fmt"
)

// Release group step and run states.
const (
	GroupPending    = "pending"
	GroupDeploying  = "deploying"
	GroupHealthy    = "healthy"
	GroupFailed     = "failed"
	GroupSkipped    = "skipped"
	GroupRolledBack = "rolled_back"
	GroupBuilding   = "building"
	GroupBuilt      = "built"

	GroupRunBuilding = "building"
	// GroupRunWaiting means every build is done and an approval is open.
	GroupRunWaiting    = "waiting_approval"
	GroupRunCancelled  = "cancelled"
	GroupRunExpired    = "expired"
	GroupRunRunning    = "running"
	GroupRunSucceeded  = "succeeded"
	GroupRunRolledBack = "rolled_back"
	// GroupRunFailed means at least one app could not be put back.
	GroupRunFailed = "failed"
)

// GroupStep is one app of a release group run, in deploy order.
type GroupStep struct {
	App      string `json:"app"`
	Image    string `json:"image"`
	Previous string `json:"previous_image"`
	// Deployed is what the app was saved with, digest included; empty when nothing was saved.
	Deployed string `json:"deployed_image,omitempty"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	// Ref is the git ref this member is built from; empty for an image member.
	Ref            string `json:"ref,omitempty"`
	Commit         string `json:"commit_sha,omitempty"`
	PreviousCommit string `json:"previous_commit_sha,omitempty"`
	ImageID        string `json:"image_id,omitempty"`
	BuildID        string `json:"build_id,omitempty"`
	AttemptID      string `json:"attempt_id,omitempty"`
	// Warnings is the migration safety note an approver reads before deciding.
	Warnings      string `json:"warnings,omitempty"`
	NeedsApproval bool   `json:"needs_approval,omitempty"`
	Approved      bool   `json:"approved,omitempty"`
	ApprovalID    string `json:"approval_id,omitempty"`
	// Rev is the app's settings revision when approval was asked; an edit voids the approval.
	Rev int64 `json:"rev,omitempty"`
}

// GroupTarget performs one step.
type GroupTarget interface {
	// Deploy ships the step and returns once the app is healthy. deployed is set even on an
	// error when the app was changed.
	Deploy(ctx context.Context, s GroupStep) (deployed string, err error)
	// Restore puts the app back on the step's previous image.
	Restore(ctx context.Context, s GroupStep) error
}

// BuildGroup builds every step with a ref, in order. It stops at the first failure so nothing
// is rolled out, and reports the run state: empty means every build succeeded. A state that cannot
// be saved fails the step, like in RunGroup.
func BuildGroup(ctx context.Context, build func(context.Context, *GroupStep) error, steps []GroupStep, save func([]GroupStep) error) string {
	// ref: abad80dae37c
	for i := range steps {
		s := &steps[i]
		if s.Ref == "" {
			continue
		}
		s.Status = GroupBuilding
		err := save(steps)
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = build(ctx, s)
		}
		if err != nil {
			result := GroupRunFailed
			s.Status, s.Error = GroupFailed, err.Error()
			if errors.Is(ctx.Err(), context.Canceled) {
				result, s.Status, s.Error = GroupRunCancelled, GroupSkipped, ""
			}
			for j := range steps {
				if j != i && steps[j].Status != GroupBuilt {
					steps[j].Status = GroupSkipped
				}
			}
			_ = save(steps)
			return result
		}
		s.Status = GroupBuilt
		_ = save(steps)
	}
	return ""
}

// RunGroup deploys steps in order, stops at the first failure and restores every app
// already touched, newest first. save is called after each change of state; no app is deployed
// when the step before it could not be saved.
func RunGroup(ctx context.Context, t GroupTarget, steps []GroupStep, save func([]GroupStep) error) string {
	for i := range steps {
		s := &steps[i]
		s.Status = GroupDeploying
		err := save(steps)
		if err == nil {
			s.Deployed, err = t.Deploy(ctx, *s)
		}
		if err != nil {
			s.Status, s.Error = GroupFailed, err.Error()
			for j := i + 1; j < len(steps); j++ {
				steps[j].Status = GroupSkipped
			}
			_ = save(steps)
			return RestoreGroup(ctx, t, steps[:i+1], save, steps)
		}
		s.Status = GroupHealthy
		// The next step saves again and stops the run when it cannot.
		_ = save(steps)
	}
	return GroupRunSucceeded
}

// RestoreGroup puts touched back on their previous images in reverse order; all is what gets saved.
// A failed save never stops a restore.
func RestoreGroup(ctx context.Context, t GroupTarget, touched []GroupStep, save func([]GroupStep) error, all []GroupStep) string {
	result := GroupRunRolledBack
	for i := len(touched) - 1; i >= 0; i-- {
		s := &touched[i]
		if s.Status == GroupSkipped || s.Status == GroupPending || s.Previous == "" {
			continue
		}
		if err := t.Restore(ctx, *s); err != nil {
			s.Status, s.Error = GroupFailed, fmt.Sprintf("could not restore %s: %v", s.Previous, err)
			result = GroupRunFailed
		} else {
			s.Status = GroupRolledBack
		}
		_ = save(all)
	}
	return result
}
