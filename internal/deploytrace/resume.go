package deploytrace

import (
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// StepResume says what a control plane restart left of a deploy.
const StepResume = "resume"

// Reason codes of a StepResume row.
const (
	ResumeContinued = "rollout_continues"
	ResumeStopped   = "not_resumed"
)

// ResumeStep is the row boot recovery writes; continued means the reconciler finishes the rollout by itself.
func ResumeStep(attemptID string, continued bool, at time.Time) store.DeployTraceStep {
	// ref: 1f574424a576
	s := store.DeployTraceStep{
		AttemptID: attemptID, Key: StepResume, Step: StepResume, StartedAt: at, EndedAt: at,
		Status: store.TraceStatusWarning, Reason: ResumeStopped,
		Detail: "The control plane restarted while this deploy was running, so it was not resumed. Some of its changes may already be applied, for example some services of a compose app. Deploy it again to retry.",
	}
	if continued {
		s.Status, s.Reason = store.TraceStatusDone, ResumeContinued
		s.Detail = "The control plane restarted after this deploy cut over. The rollout was resumed, nothing to do."
	}
	return s
}
