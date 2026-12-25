package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type pipelineTestReportStore interface {
	ListPipelineTestReports(ctx context.Context, runID string) (map[string]store.PipelineTestReport, error)
}

// pipelineTestReports is best effort: a read problem never hides the run itself.
func (rt *Router) pipelineTestReports(ctx context.Context, runID string) map[string]store.PipelineTestReport {
	// ref: 26878c11fffa
	st, ok := rt.pipelineStore.(pipelineTestReportStore)
	if !ok {
		return nil
	}
	reports, err := st.ListPipelineTestReports(ctx, runID)
	if err != nil {
		rt.logger.Warn("api: list pipeline test reports failed", slog.String("run_id", runID), slog.String("error", err.Error()))
	}
	return reports
}

func testReportCounts(r store.PipelineTestReport) string {
	s := fmt.Sprintf("%d tests, %d failed, %d errors, %d skipped", r.Total, r.Failed, r.Errored, r.Skipped)
	if r.Truncated {
		s += " (incomplete, over a report limit)"
	}
	return s
}

// testFailuresQuotable keeps test output off checks that anyone can read.
func testFailuresQuotable(run store.PipelineRun, r store.PipelineTestReport, limit int, private func() bool) bool {
	return run.Isolation != store.PipelineIsolationFork && limit > 0 && len(r.Failures) > 0 &&
		(run.Isolation == store.PipelineIsolationRestricted && pipeline.PullRequestRun(run) || private())
}

// testReportSummary is the check run text. Names and messages are quoted only
// where a log excerpt would be allowed: never for forks or public repositories.
func (rt *Router) testReportSummary(ctx context.Context, run store.PipelineRun, r store.PipelineTestReport, private func() bool) string {
	var b strings.Builder
	b.WriteString("Tests: " + testReportCounts(r) + "\n")
	if len(r.Muted) > 0 {
		fmt.Fprintf(&b, "Passed with %d muted test failure(s)\n", len(r.Muted))
	}
	limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPipelineReportCheckFailures)
	if !testFailuresQuotable(run, r, limit, private) {
		return b.String()
	}
	b.WriteString("\n```text\n")
	for _, f := range r.Failures[:min(limit, len(r.Failures))] {
		msg, _, _ := strings.Cut(firstNonEmptyStr(f.Message, f.Detail), "\n")
		b.WriteString(excerptLine(strings.TrimSpace(f.Class+" "+f.Name)+": "+msg) + "\n")
	}
	b.WriteString("```\n")
	return b.String()
}
