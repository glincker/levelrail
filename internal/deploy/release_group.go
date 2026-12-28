package deploy

import (
	"context"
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
}

// GroupTarget performs one step.
type GroupTarget interface {
	// Deploy ships the step and returns once the app is healthy. deployed is set even on an
	// error when the app was changed.
	Deploy(ctx context.Context, s GroupStep) (deployed string, err error)
	// Restore puts the app back on the step's previous image.
	Restore(ctx context.Context, s GroupStep) error
}

// RunGroup deploys steps in order, stops at the first failure and restores every app
// already touched, newest first. save is called after each change of state.
func RunGroup(ctx context.Context, t GroupTarget, steps []GroupStep, save func([]GroupStep)) string {
	for i := range steps {
		s := &steps[i]
		s.Status = GroupDeploying
		save(steps)
		deployed, err := t.Deploy(ctx, *s)
		s.Deployed = deployed
		if err != nil {
			s.Status, s.Error = GroupFailed, err.Error()
			for j := i + 1; j < len(steps); j++ {
				steps[j].Status = GroupSkipped
			}
			save(steps)
			return RestoreGroup(ctx, t, steps[:i+1], save, steps)
		}
		s.Status = GroupHealthy
		save(steps)
	}
	return GroupRunSucceeded
}

// RestoreGroup puts touched back on their previous images in reverse order; all is what gets saved.
func RestoreGroup(ctx context.Context, t GroupTarget, touched []GroupStep, save func([]GroupStep), all []GroupStep) string {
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
		save(all)
	}
	return result
}
