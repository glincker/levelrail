package pipeline

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// gateEnvironment holds the job for approval when its environment is protected
// or unknown, and records the gate row as skipped otherwise. It returns true
// when the job is parked.
func (jr *jobRun) gateEnvironment(ctx context.Context, k int) bool {
	// ref: cfe55721f442
	env := jr.jd.Environment
	protected, found := true, false
	if f := jr.e.cfg.EnvironmentProtected; f != nil {
		protected, found = f(ctx, jr.run.AppName, env)
	}
	if !protected {
		jr.setStep(ctx, k, store.PipelineStatusSkipped, "environment "+env+" is not protected", nil, 0)
		return false
	}
	msg := "Approval required to run in " + env
	if !found {
		msg = "Environment " + env + " was not found in the project, approval required"
	}
	return jr.gateApproval(ctx, k, Step{With: map[string]string{"message": msg, "approvers": "deploy"}})
}
