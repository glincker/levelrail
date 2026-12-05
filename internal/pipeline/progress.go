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
	return e.rerunPullRequest(ctx, runID, actor, baseBranch, "a pull request comment", p)
}

// RerunFromCheck repeats a pull request run for a forge re-run request. Other
// triggers are refused: forge write access must not redeploy old commits.
func (e *Engine) RerunFromCheck(ctx context.Context, runID, actor, baseBranch string, p store.Pipeline) (store.PipelineRun, error) {
	return e.rerunPullRequest(ctx, runID, actor, baseBranch, "its check", p)
}

func (e *Engine) rerunPullRequest(ctx context.Context, runID, actor, baseBranch, via string, p store.Pipeline) (store.PipelineRun, error) {
	old, err := e.cfg.Store.GetPipelineRun(ctx, runID)
	if err != nil {
		return store.PipelineRun{}, err
	}
	if p.ID != old.PipelineID || old.TriggerKind != TriggerPullRequest || old.Isolation == store.PipelineIsolationFork || old.HoldState != "" {
		return store.PipelineRun{}, fmt.Errorf("pipeline: run %q cannot be rerun from %s", runID, via)
	}
	var inputs map[string]string
	_ = json.Unmarshal([]byte(old.InputsJSON), &inputs)
	return e.Start(ctx, p, StartOptions{
		Trigger: TriggerPullRequest, Actor: actor, Ref: old.Ref, SHA: old.CommitSHA, Inputs: inputs,
		BaseBranch: baseBranch, Isolation: old.Isolation, PRNumber: old.PRNumber,
		RerunNote: fmt.Sprintf("rerun of run #%d requested from %s", old.Number, via),
	})
}
