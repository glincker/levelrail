package runtimesettings

import "time"

// Settings for reporting pipeline runs back to the git forge.
const (
	KeyPipelineCheckRuns       = "pipelines.check_runs"
	KeyPipelinePostStatus      = "pipelines.post_commit_status"
	KeyPipelinePRComment       = "pipelines.pr_comment"
	KeyPipelinePRExcerptLines  = "pipelines.pr_comment_excerpt_lines"
	KeyPipelineReportRetry     = "pipelines.report_retry_after"
	KeyPipelineStatusLinks     = "pipelines.status_links"
	KeyPipelineStatusLinkTTL   = "pipelines.status_link_ttl"
	pipelinePRExcerptLinesCeil = 40
)

func init() {
	// ref: 9b1f86ce72eb
	Register(Definition{
		Key: KeyPipelineCheckRuns, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_PIPELINE_CHECK_RUNS", Apply: ApplyLive,
		Title:       "Pipelines: GitHub check runs",
		Description: "Reports runs and jobs as GitHub check runs when the GitHub App may write checks, and falls back to commit statuses when it may not. Applies to the next report.",
	})
	Register(Definition{
		Key: KeyPipelinePostStatus, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Env: "APP_PIPELINE_POST_COMMIT_STATUS", Apply: ApplyLive,
		Title:       "Pipelines: post commit status",
		Description: "Posts a commit status for every run that has a commit: pending at the start, success or failure at the end, linking to the run page. Only apps with a wired repository post anything. A failed post never fails the run, it is recorded on the run as a warning. Applies to the next report.",
	})
	Register(Definition{
		Key: KeyPipelinePRComment, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_PIPELINE_PR_COMMENT", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Pipelines: pull request progress comment",
		Description: "Keeps one comment on a pull request with stages, durations and a short redacted failure excerpt. Anyone who can read the pull request can read it. Fork pull requests never get an excerpt.",
	})
	registerLimit(Definition{
		Key: KeyPipelinePRExcerptLines, Category: CategoryDeploys, Default: "15", Env: "APP_PIPELINE_PR_COMMENT_EXCERPT_LINES", Apply: ApplyLive,
		Title:       "Pipelines: failure excerpt lines",
		Description: "Log lines quoted from the first failed job in the pull request comment, from 0 (none) to 40.",
	}, 0, pipelinePRExcerptLinesCeil)
	Register(Definition{
		Key: KeyPipelineReportRetry, Category: CategoryDeploys, Kind: KindDuration, Default: "1m",
		Env: "APP_PIPELINE_REPORT_RETRY_AFTER", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Pipelines: forge report retry delay",
		Description: "How long progress reporting waits after the forge refuses or fails a call, from 10s to 1h.",
	})
	Register(Definition{
		Key: KeyPipelineStatusLinks, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_PIPELINE_STATUS_LINKS", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Pipelines: signed status links",
		Description: "Allows expiring, revocable links that show one run's status without signing in. No logs, no secrets, no actions. Turning it off disables every existing link.",
	})
	Register(Definition{
		Key: KeyPipelineStatusLinkTTL, Category: CategorySecurity, Kind: KindDuration, Default: "24h",
		Env: "APP_PIPELINE_STATUS_LINK_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Minute, 168*time.Hour),
		Title:       "Pipelines: status link lifetime",
		Description: "How long a new status link works, from 5m to 168h.",
	})
}
