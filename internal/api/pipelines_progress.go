package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	pipelineCommentRuns    = 50
	pipelineCommentJobs    = 60
	pipelineExcerptLineMax = 200
	pipelineProgressBound  = 30 * time.Second
)

type checkRunClient interface {
	CreateCheckRun(ctx context.Context, instanceURL, token, owner, repo string, spec githubapp.CheckRunSpec) (int64, error)
	UpdateCheckRun(ctx context.Context, instanceURL, token, owner, repo string, id int64, spec githubapp.CheckRunSpec) error
}

type pipelineReportStore interface {
	GetPipelineRun(ctx context.Context, id string) (store.PipelineRun, error)
	GetPipeline(ctx context.Context, id string) (store.Pipeline, error)
	ListPipelineJobs(ctx context.Context, runID string) ([]store.PipelineJob, error)
	GetPipelineRunCheck(ctx context.Context, runID, jobKey string) (int64, string, error)
	SetPipelineRunCheck(ctx context.Context, runID, jobKey string, id int64, fingerprint string) error
	GetPipelinePRComment(ctx context.Context, app string, pr int) (int64, string, error)
	SetPipelinePRComment(ctx context.Context, app string, pr int, id int64, fingerprint string) error
	ListPipelineRunsForPR(ctx context.Context, app string, pr, limit int) ([]store.PipelineRun, error)
	TailPipelineJobLogs(ctx context.Context, runID, jobKey string, n int) ([]string, error)
}

// pipelineProgress coalesces progress reports per run and remembers forge refusals.
type pipelineProgress struct {
	mu      sync.Mutex
	active  map[string]bool
	again   map[string]bool
	blocked map[string]time.Time
	// write serializes check and comment creation so nothing is posted twice.
	write sync.Mutex
	// dispatch runs a report off the engine's tick; tests run it inline.
	dispatch func(func())
}

func (p *pipelineProgress) isBlocked(key string, now time.Time) bool {
	// ref: a82917574f1d
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.blocked[key])
}

func (p *pipelineProgress) block(key string, until time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.blocked == nil || len(p.blocked) >= defaultLimiterMaxKeys {
		p.blocked = map[string]time.Time{}
	}
	p.blocked[key] = until
}

// PipelineProgress returns the engine hook that mirrors a run to its forge.
func (rt *Router) PipelineProgress() func(runID string) { return rt.queuePipelineProgress }

func (rt *Router) queuePipelineProgress(runID string) {
	p := &rt.pipelineProg
	p.mu.Lock()
	if p.active == nil {
		p.active, p.again = map[string]bool{}, map[string]bool{}
	}
	if p.active[runID] {
		p.again[runID] = true
		p.mu.Unlock()
		return
	}
	p.active[runID] = true
	dispatch := p.dispatch
	p.mu.Unlock()
	if dispatch == nil {
		dispatch = func(f func()) { go f() }
	}
	dispatch(func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), pipelineProgressBound)
			rt.syncPipelineProgress(ctx, runID)
			cancel()
			p.mu.Lock()
			if !p.again[runID] {
				delete(p.active, runID)
				p.mu.Unlock()
				return
			}
			delete(p.again, runID)
			p.mu.Unlock()
		}
	})
}

// pipelineForge resolves where a run reports, nil when it should not.
func (rt *Router) pipelineForge(ctx context.Context, app string) *forge {
	if !gitStatusEnabled() || rt.gitSources == nil {
		return nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if err != nil || !gs.ReportStatus {
		return nil
	}
	f, err := rt.resolveForge(ctx, gs)
	if err != nil || f.kind != forgeGitHub {
		return nil
	}
	return f
}

func (rt *Router) syncPipelineProgress(ctx context.Context, runID string) {
	st, ok := rt.pipelineStore.(pipelineReportStore)
	if !ok {
		return
	}
	checks := rt.runtimeSettings.Bool(ctx, runtimesettings.KeyPipelineCheckRuns)
	comments := rt.runtimeSettings.Bool(ctx, runtimesettings.KeyPipelinePRComment)
	run, err := st.GetPipelineRun(ctx, runID)
	if err != nil || run.CommitSHA == "" {
		return
	}
	// The preview comment has its own opt-in, so it does not depend on the settings below.
	rt.refreshPreviewTests(ctx, run)
	if !checks && !comments {
		return
	}
	def, err := pipeline.Parse([]byte(run.Definition))
	if err != nil || !def.ReportsStatus() {
		return
	}
	f := rt.pipelineForge(ctx, run.AppName)
	if f == nil {
		return
	}
	jobs, err := st.ListPipelineJobs(ctx, run.ID)
	if err != nil {
		return
	}
	if checks {
		rt.syncPipelineChecks(ctx, st, f, run, def, jobs)
	}
	if comments && run.PRNumber > 0 {
		rt.syncPipelineComment(ctx, st, f, run)
	}
}

func (rt *Router) pipelineRetryAt(ctx context.Context) time.Time {
	return time.Now().Add(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyPipelineReportRetry))
}

func (rt *Router) pipelineName(ctx context.Context, st pipelineReportStore, run store.PipelineRun, fallback string) string {
	if p, err := st.GetPipeline(ctx, run.PipelineID); err == nil {
		return p.Name
	}
	return fallback
}

func (rt *Router) runLink(ctx context.Context, run store.PipelineRun) string {
	return rt.dashboardLink(ctx, "/apps/"+run.AppName+"/pipelines/runs/"+run.ID)
}

// checkState maps a run or job status to a check run status and conclusion.
func checkState(status string) (string, string) {
	switch status {
	case store.PipelineStatusRunning:
		return "in_progress", ""
	case store.PipelineStatusSucceeded:
		return "completed", "success"
	case store.PipelineStatusFailed:
		return "completed", "failure"
	case store.PipelineStatusCancelled:
		return "completed", "cancelled"
	case store.PipelineStatusSkipped:
		return "completed", "skipped"
	}
	return "queued", ""
}

// upsertPipelineCheck creates or updates one check run, skipping unchanged ones.
func (rt *Router) upsertPipelineCheck(ctx context.Context, st pipelineReportStore, f *forge, runID, jobKey string, spec githubapp.CheckRunSpec) error {
	c, ok := f.github.(checkRunClient)
	if !ok {
		return errNoForge
	}
	blockKey := "checks:" + f.repo
	if rt.pipelineProg.isBlocked(blockKey, time.Now()) {
		return errNoForge
	}
	rt.pipelineProg.write.Lock()
	defer rt.pipelineProg.write.Unlock()
	id, last, err := st.GetPipelineRunCheck(ctx, runID, jobKey)
	if err != nil {
		return err
	}
	fp := strings.Join([]string{spec.Status, spec.Conclusion, spec.Title}, "|")
	if id != 0 && last == fp {
		return nil
	}
	owner, repo := f.ownerName()
	send := func() error {
		if id != 0 {
			return c.UpdateCheckRun(ctx, f.instanceURL, f.token, owner, repo, id, spec)
		}
		created, err := c.CreateCheckRun(ctx, f.instanceURL, f.token, owner, repo, spec)
		id = created
		return err
	}
	err = send()
	// Annotations come from test output, so a refused one must not cost the check itself.
	if len(spec.Annotations) > 0 && isForgeStatus(err, http.StatusUnprocessableEntity) {
		spec.Annotations = nil
		err = send()
	}
	if err != nil {
		rt.pipelineProg.block(blockKey, rt.pipelineRetryAt(ctx))
		return fmt.Errorf("check run: %w", err)
	}
	return st.SetPipelineRunCheck(ctx, runID, jobKey, id, fp)
}

// syncPipelineChecks keeps one check per job. The run level check is written
// here only while queued; after that the commit status report owns it.
func (rt *Router) syncPipelineChecks(ctx context.Context, st pipelineReportStore, f *forge, run store.PipelineRun, def *pipeline.Definition, jobs []store.PipelineJob) {
	name := rt.pipelineName(ctx, st, run, def.Name)
	link := rt.runLink(ctx, run)
	if run.Status == store.PipelineStatusQueued {
		title := fmt.Sprintf("Run #%d is queued", run.Number)
		spec := githubapp.CheckRunSpec{Name: rt.pipelineContext(name), HeadSHA: run.CommitSHA, Status: "queued", DetailsURL: link, Title: title, Summary: title}
		if err := rt.upsertPipelineCheck(ctx, st, f, run.ID, "", spec); err != nil && !errors.Is(err, errNoForge) {
			rt.logger.Info("api: pipeline check run not posted", slog.String("run_id", run.ID), slog.String("error", describeForgeError(err)))
		}
		return
	}
	reports := rt.pipelineTestReports(ctx, run.ID)
	private := sync.OnceValue(func() bool { return rt.repoIsPrivate(ctx, f) })
	for _, j := range jobs {
		status, conclusion := checkState(j.Status)
		title := j.Status + jobDuration(j)
		spec := githubapp.CheckRunSpec{
			Name: name + " / " + j.Key, HeadSHA: run.CommitSHA,
			Status: status, Conclusion: conclusion, DetailsURL: link, Title: title, Summary: title,
		}
		if rep, ok := reports[j.Key]; ok && status == "completed" {
			spec.Title = title + ": " + testReportCounts(rep)
			spec.Summary = title + "\n\n" + rt.testReportSummary(ctx, run, rep, private)
			spec.Annotations = rt.testFailureAnnotations(ctx, f.repo, run, rep, private)
		}
		if err := rt.upsertPipelineCheck(ctx, st, f, run.ID, j.Key, spec); err != nil {
			if !errors.Is(err, errNoForge) {
				rt.logger.Info("api: pipeline job check run not posted", slog.String("run_id", run.ID), slog.String("error", describeForgeError(err)))
			}
			return
		}
	}
}

// pipelineContext mirrors the context name the engine reports commit statuses under.
func (rt *Router) pipelineContext(name string) string {
	prefix := ""
	if rt.brand != nil {
		prefix = rt.brand.ShortName
	}
	return prefix + "/pipeline/" + name
}

func isForgeNotFound(err error) bool { return isForgeStatus(err, http.StatusNotFound) }

func isForgeStatus(err error, status int) bool {
	var apiErr *gitprovider.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

// reportRunCheck posts the run level check and reports whether it replaces the
// commit status. Any failure, including a missing checks permission, returns false.
func (rt *Router) reportRunCheck(ctx context.Context, f *forge, req pipeline.ReportRequest, target string) bool {
	st, ok := rt.pipelineStore.(pipelineReportStore)
	if !ok || f.kind != forgeGitHub || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyPipelineCheckRuns) {
		return false
	}
	status, conclusion := "completed", ""
	switch req.State {
	case pipeline.ReportPending:
		status = "in_progress"
	case pipeline.ReportSuccess:
		conclusion = "success"
	case pipeline.ReportFailure:
		conclusion = "failure"
	default:
		conclusion = "cancelled"
	}
	spec := githubapp.CheckRunSpec{Name: req.Context, HeadSHA: req.SHA, Status: status, Conclusion: conclusion, DetailsURL: target, Title: req.Description, Summary: req.Description}
	if err := rt.upsertPipelineCheck(ctx, st, f, req.RunID, "", spec); err != nil {
		if !errors.Is(err, errNoForge) {
			rt.logger.Info("api: pipeline check run refused, using commit status", slog.String("run_id", req.RunID), slog.String("error", describeForgeError(err)))
		}
		return false
	}
	return true
}

func jobDuration(j store.PipelineJob) string {
	if j.StartedAt == nil || j.FinishedAt == nil {
		return ""
	}
	return " in " + j.FinishedAt.Sub(*j.StartedAt).Round(time.Second).String()
}

func pipelineCommentMarkerFor(app string) string { return "<!-- pipeline-progress:" + app + " -->" }

// excerptLine makes one log line safe inside a fenced block.
func excerptLine(s string) string {
	s = secretmask.Mask(s)
	s = strings.ToValidUTF8(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' {
			return -1
		}
		return r
	}, s), "")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "`", "'"), "@", "@\u200b")
	if len(s) > pipelineExcerptLineMax {
		s = strings.ToValidUTF8(s[:pipelineExcerptLineMax], "") + "..."
	}
	return s
}

// excerptAllowed keeps logs that may hold secrets off pull requests anyone can
// read. Fork output is attacker controlled, so it is never quoted.
func excerptAllowed(run store.PipelineRun, private func() bool) bool {
	if run.TriggerKind != pipeline.TriggerPullRequest || run.Isolation == store.PipelineIsolationFork {
		return false
	}
	return run.Isolation == store.PipelineIsolationRestricted || private()
}

// repoIsPrivate is false whenever the forge cannot say.
func (rt *Router) repoIsPrivate(ctx context.Context, f *forge) bool {
	if rt.githubAppClient == nil {
		return false
	}
	owner, name := f.ownerName()
	repo, err := rt.githubAppClient.GetRepo(ctx, f.instanceURL, f.token, owner, name)
	if err != nil {
		rt.logger.Info("api: repository visibility unknown, log excerpt left out", slog.String("error", describeForgeError(err)))
		return false
	}
	return repo.Private
}

// renderPipelineComment lists the latest run of each pipeline on head's commit.
func (rt *Router) renderPipelineComment(ctx context.Context, st pipelineReportStore, f *forge, head store.PipelineRun, runs []store.PipelineRun) string {
	var b strings.Builder
	b.WriteString(prCommentMarker + "\n" + pipelineCommentMarkerFor(head.AppName) + "\n")
	fmt.Fprintf(&b, "### Pipelines for %s\n", codeSpan(shortSHA(head.CommitSHA)))
	seen := map[string]bool{}
	lines := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPipelinePRExcerptLines)
	excerpted := false
	rows := 0
	private := sync.OnceValue(func() bool { return rt.repoIsPrivate(ctx, f) })
	for _, r := range runs {
		if r.CommitSHA != head.CommitSHA || seen[r.PipelineID] {
			continue
		}
		seen[r.PipelineID] = true
		fmt.Fprintf(&b, "\n**%s** run %d: %s", sanitizeCommentText(rt.pipelineName(ctx, st, r, "pipeline"), prCommentFieldMax), r.Number, r.Status)
		if link := rt.runLink(ctx, r); link != "" {
			fmt.Fprintf(&b, " ([view run](%s), sign in required)", link)
		}
		b.WriteString("\n")
		jobs, err := st.ListPipelineJobs(ctx, r.ID)
		if err != nil || len(jobs) == 0 {
			continue
		}
		b.WriteString("\n| Stage | Job | Status | Duration |\n| --- | --- | --- | --- |\n")
		failed := ""
		for _, j := range jobs {
			if failed == "" && j.Status == store.PipelineStatusFailed {
				failed = j.Key
			}
			if rows++; rows > pipelineCommentJobs {
				continue
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", sanitizeCommentText(j.Stage, prCommentFieldMax), sanitizeCommentText(j.Key, prCommentFieldMax), j.Status, strings.TrimPrefix(jobDuration(j), " in "))
		}
		if failed == "" || excerpted || lines <= 0 || !excerptAllowed(r, private) {
			continue
		}
		tail, err := st.TailPipelineJobLogs(ctx, r.ID, failed, lines)
		if err != nil || len(tail) == 0 {
			continue
		}
		excerpted = true
		fmt.Fprintf(&b, "\nLast log lines of %s:\n\n```text\n", codeSpan(failed))
		for _, l := range tail {
			b.WriteString(excerptLine(l) + "\n")
		}
		b.WriteString("```\n")
	}
	return b.String()
}

func (rt *Router) syncPipelineComment(ctx context.Context, st pipelineReportStore, f *forge, run store.PipelineRun) {
	blockKey := fmt.Sprintf("comment:%s#%d", f.repo, run.PRNumber)
	if rt.githubAppClient == nil || rt.pipelineProg.isBlocked(blockKey, time.Now()) {
		return
	}
	rt.pipelineProg.write.Lock()
	defer rt.pipelineProg.write.Unlock()
	runs, err := st.ListPipelineRunsForPR(ctx, run.AppName, run.PRNumber, pipelineCommentRuns)
	if err != nil || len(runs) == 0 {
		return
	}
	// The newest run's commit is shown, so a late older run cannot rewind the comment.
	body := rt.renderPipelineComment(ctx, st, f, runs[0], runs)
	id, last, err := st.GetPipelinePRComment(ctx, run.AppName, run.PRNumber)
	if err != nil {
		return
	}
	fp := tokenFingerprint(body)
	if id != 0 && last == fp {
		return
	}
	owner, repo := f.ownerName()
	if id != 0 {
		err = rt.githubAppClient.UpdateIssueComment(ctx, f.instanceURL, f.token, owner, repo, id, body)
		if isForgeNotFound(err) {
			id = 0
		}
	}
	if id == 0 {
		id, err = rt.githubAppClient.CreateIssueComment(ctx, f.instanceURL, f.token, owner, repo, run.PRNumber, body)
	}
	if err != nil {
		rt.pipelineProg.block(blockKey, rt.pipelineRetryAt(ctx))
		rt.logger.Info("api: pipeline pull request comment not posted", slog.String("app_name", run.AppName), slog.String("error", describeForgeError(err)))
		return
	}
	if err := st.SetPipelinePRComment(ctx, run.AppName, run.PRNumber, id, fp); err != nil {
		rt.logger.Warn("api: record pipeline comment failed", slog.String("error", err.Error()))
	}
}
