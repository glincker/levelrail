package pipeline

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

func (e *Engine) progress(runID string) {
	// ref: 85ad863b9b0c
	if e.cfg.Progress != nil {
		e.cfg.Progress(runID)
	}
}

// RerunPullRequest runs a pull request run again as a pull request run, so the
// rerun keeps the same trust level, caches and placement as the original.
func (e *Engine) RerunPullRequest(ctx context.Context, runID, actor, baseBranch string, p store.Pipeline) (store.PipelineRun, error) {
	old, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if err != nil {
		return store.PipelineRun{}, err
	}
	if p.ID != old.PipelineID || old.TriggerKind != TriggerPullRequest || old.Isolation == store.PipelineIsolationFork || old.HoldState != "" {
		return store.PipelineRun{}, fmt.Errorf("pipeline: run %q cannot be rerun from its pull request", runID)
	}
	var inputs map[string]string
	_ = json.Unmarshal([]byte(old.InputsJSON), &inputs)
	return e.Start(ctx, p, StartOptions{
		Trigger: TriggerPullRequest, Actor: actor, Ref: old.Ref, SHA: old.CommitSHA, Inputs: inputs,
		BaseBranch: baseBranch, Isolation: old.Isolation, PRNumber: old.PRNumber,
		RerunNote: fmt.Sprintf("rerun of run #%d requested by a pull request comment", old.Number),
	})
}

// RerunFromCheck repeats a run at its commit for a forge re-run request. It
// keeps the trigger and trust level, and never lifts a hold or a fork policy.
func (e *Engine) RerunFromCheck(ctx context.Context, runID, actor, baseBranch string, p store.Pipeline) (store.PipelineRun, error) {
	old, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if err != nil {
		return store.PipelineRun{}, err
	}
	if p.ID != old.PipelineID || old.TriggerKind == TriggerMergeGroup {
		return store.PipelineRun{}, fmt.Errorf("pipeline: run %q cannot be rerun from a check", runID)
	}
	isolation, prNumber := InheritedTrust(old)
	hold := InheritedHold(old)
	if isolation == store.PipelineIsolationFork {
		def, issues := Validate([]byte(p.YAML))
		if len(issues) > 0 || def.On.PullRequest == nil {
			return store.PipelineRun{}, fmt.Errorf("pipeline: %q no longer accepts fork pull requests", p.Name)
		}
		switch def.On.PullRequest.ForkPolicy() {
		case ForksAllow:
		case ForksApprove:
			hold = "rerun of a pull request from a fork needs an approver"
		default:
			return store.PipelineRun{}, fmt.Errorf("pipeline: %q blocks pull requests from forks", p.Name)
		}
	}
	var inputs map[string]string
	_ = json.Unmarshal([]byte(old.InputsJSON), &inputs)
	return e.Start(ctx, p, StartOptions{
		Hold: hold, Trigger: old.TriggerKind, Actor: actor, Ref: old.Ref, SHA: old.CommitSHA, Inputs: inputs,
		Payload: []byte(old.TriggerPayload), PayloadContentType: old.TriggerContentType,
		BaseBranch: baseBranch, Isolation: isolation, PRNumber: prNumber,
		RerunNote: fmt.Sprintf("rerun of run #%d requested from its check", old.Number),
	})
}
