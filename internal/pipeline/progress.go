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
	})
}
