package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	previewTestsPrefix    = "- **Tests:** "
	previewCoveragePrefix = "- **Coverage:** "
	previewUpdatedPrefix  = "- **Last updated:** "
)

// previewTestLines sums the test reports of the finished runs on the preview's
// commit. Only numbers are returned, so it is safe for forks and public repositories.
func (rt *Router) previewTestLines(ctx context.Context, p store.PreviewEnvironment) []string {
	// ref: ec7df81b0247
	st, ok := rt.pipelineStore.(pipelineReportStore)
	if !ok || p.HeadSHA == "" || p.PRNumber <= 0 {
		return nil
	}
	runs, err := st.ListPipelineRunsForPR(ctx, p.AppName, p.PRNumber, pipelineCommentRuns)
	if err != nil {
		rt.logger.Warn("api: list pipeline runs for preview comment failed", slog.String("app_name", p.AppName), slog.String("error", err.Error()))
		return nil
	}
	var sum store.PipelineTestReport
	var covered, lines float64
	seen := map[string]bool{}
	for _, r := range runs {
		if r.CommitSHA != p.HeadSHA || seen[r.PipelineID] {
			continue
		}
		seen[r.PipelineID] = true
		// A rerun in progress hides the older result instead of showing a stale one.
		if !store.IsPipelineTerminal(r.Status) {
			continue
		}
		for _, rep := range rt.pipelineTestReports(ctx, r.ID) {
			sum.Total += rep.Total
			sum.Failed += rep.Failed
			sum.Errored += rep.Errored
			sum.Skipped += rep.Skipped
			sum.Truncated = sum.Truncated || rep.Truncated
			if rep.Coverage != nil {
				covered += float64(rep.Coverage.LinesCovered)
				lines += float64(rep.Coverage.LinesTotal)
			}
		}
	}
	var out []string
	if sum.Total > 0 {
		out = append(out, previewTestsPrefix+testReportCounts(sum))
	}
	if lines > 0 {
		out = append(out, fmt.Sprintf("%s%.1f%% of lines", previewCoveragePrefix, 100*min(covered/lines, 1)))
	}
	return out
}

// withPreviewTestLines swaps the test lines of a finished preview's comment. It
// reports false for any other state, whose own update will carry the lines.
func withPreviewTestLines(body string, lines []string) (string, bool) {
	var out []string
	finished, placed := false, false
	for _, l := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		if !placed {
			switch {
			case strings.HasPrefix(l, previewTestsPrefix), strings.HasPrefix(l, previewCoveragePrefix):
				continue
			case l == "- **Status:** "+previewCommentReady, l == "- **Status:** "+previewCommentFailed:
				finished = true
			case strings.HasPrefix(l, previewUpdatedPrefix):
				out = append(out, lines...)
				placed = true
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), finished && placed
}

// refreshPreviewTests adds a finished run's results to a preview comment that
// was posted before the tests ended. Failures are logged, never returned.
func (rt *Router) refreshPreviewTests(ctx context.Context, run store.PipelineRun) {
	if run.PRNumber <= 0 || !store.IsPipelineTerminal(run.Status) || rt.previewEnvironments == nil || rt.gitSources == nil {
		return
	}
	p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, run.AppName, run.PRNumber)
	if err != nil || p.CommentID == 0 || p.HeadSHA != run.CommitSHA {
		return
	}
	if p.Status != store.PreviewStatusActive && p.Status != store.PreviewStatusFailed {
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, run.AppName)
	if err != nil {
		return
	}
	c := rt.previewCommenter(ctx, *gs, *p)
	if c == nil {
		return
	}
	rt.pipelineProg.write.Lock()
	defer rt.pipelineProg.write.Unlock()
	log := rt.logger.With(slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber))
	comments, err := c.list(ctx)
	if err != nil {
		log.Info("api: read preview comment for test results failed", slog.String("error", err.Error()))
		return
	}
	for _, cm := range comments {
		if cm.ID != p.CommentID || !strings.Contains(cm.Body, previewCommentMarker(p.PreviewAppID)) {
			continue
		}
		body, ok := withPreviewTestLines(cm.Body, rt.previewTestLines(ctx, *p))
		if !ok || body == strings.ReplaceAll(cm.Body, "\r\n", "\n") {
			return
		}
		if err := c.update(ctx, cm.ID, body); err != nil {
			log.Info("api: add test results to preview comment failed", slog.String("error", err.Error()))
		}
		return
	}
}
