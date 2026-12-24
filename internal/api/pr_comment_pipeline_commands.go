package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

type pullRequestRerunner interface {
	RerunPullRequest(ctx context.Context, runID, actor, baseBranch string, p store.Pipeline) (store.PipelineRun, error)
}

// latestPRRuns returns each pipeline's newest run on the pull request's head commit.
func (rt *Router) latestPRRuns(ctx context.Context, app string, number int, sha string) ([]store.PipelineRun, bool) {
	// ref: 3a423da0232f
	st, ok := rt.pipelineStore.(pipelineReportStore)
	if !ok || rt.pipelineRunner == nil {
		return nil, false
	}
	runs, err := st.ListPipelineRunsForPR(ctx, app, number, pipelineCommentRuns)
	if err != nil {
		rt.logger.Warn("api: pr comment command: list pipeline runs failed", slog.String("error", err.Error()))
		return nil, false
	}
	seen := map[string]bool{}
	var out []store.PipelineRun
	for _, r := range runs {
		if r.CommitSHA == sha && !seen[r.PipelineID] {
			seen[r.PipelineID] = true
			out = append(out, r)
		}
	}
	return out, true
}

// prCommandCIRerun reruns failed or cancelled pipeline runs of the head commit.
// Fork runs and runs that needed approval are left to the dashboard.
func (rt *Router) prCommandCIRerun(ctx context.Context, name string, ev webhook.IssueCommentEvent, pr githubapp.PullRequest) string {
	// A fork's code must never run under a level recorded as same-repository.
	if !strings.EqualFold(pr.HeadRepoFullName, pr.BaseRepoFullName) {
		return prNotRun + "Pipeline runs of forks are rerun from the dashboard."
	}
	runs, ok := rt.latestPRRuns(ctx, name, ev.Number, pr.HeadSHA)
	rerunner, can := rt.pipelineRunner.(pullRequestRerunner)
	if !ok || !can {
		return prNotRun + "Pipelines are not available."
	}
	st, ok := rt.pipelineStore.(pipelineReportStore)
	if !ok {
		return prNotRun + "Pipelines are not available."
	}
	if frozen, reason := rt.freezeStatus(ctx, name); frozen {
		return prNotRun + "Deploys are frozen" + reasonSuffix(reason) + ", so pipelines were not rerun."
	}
	n := 0
	for _, r := range runs {
		if (r.Status != store.PipelineStatusFailed && r.Status != store.PipelineStatusCancelled) ||
			r.Isolation == store.PipelineIsolationFork || r.HoldState != "" || r.TriggerKind != pipeline.TriggerPullRequest {
			continue
		}
		p, err := st.GetPipeline(ctx, r.PipelineID)
		if err != nil || p.AppName != name || !p.Enabled {
			continue
		}
		if _, err := rerunner.RerunPullRequest(ctx, r.ID, prCommentActor(ev, ev.Commenter), pr.BaseRef, p); err != nil {
			rt.logger.Warn("api: pr comment command: rerun failed", slog.String("run_id", r.ID), slog.String("error", err.Error()))
			continue
		}
		n++
	}
	if n == 0 {
		return prNotRun + "No failed or cancelled pipeline run of this commit can be rerun from a comment."
	}
	return fmt.Sprintf("Rerunning %d pipeline run(s).", n)
}

// prCommandCICancel cancels the unfinished pipeline runs of the head commit.
func (rt *Router) prCommandCICancel(ctx context.Context, name string, ev webhook.IssueCommentEvent, pr githubapp.PullRequest) string {
	runs, ok := rt.latestPRRuns(ctx, name, ev.Number, pr.HeadSHA)
	if !ok {
		return prNotRun + "Pipelines are not available."
	}
	n := 0
	for _, r := range runs {
		// A second cancel would also stop finally blocks, so flagged runs are skipped.
		if store.IsPipelineTerminal(r.Status) || r.CancelRequested {
			continue
		}
		if err := rt.pipelineRunner.Cancel(ctx, r.ID); err != nil {
			rt.logger.Warn("api: pr comment command: cancel failed", slog.String("run_id", r.ID), slog.String("error", err.Error()))
			continue
		}
		n++
	}
	if n == 0 {
		return prNotRun + "No pipeline run of this commit is still running."
	}
	return fmt.Sprintf("Cancelling %d pipeline run(s).", n)
}
