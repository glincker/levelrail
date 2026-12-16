package runtimesettings

import "time"

// AI summary of a failed deploy: a post-failure annotation, never part of reconciliation.
const (
	KeyDeployAIFailureSummary         = "deploy.ai_failure_summary"
	KeyDeployAIFailureSummaryTimeout  = "deploy.ai_failure_summary_timeout"
	KeyDeployAIFailureSummaryMaxLines = "deploy.ai_failure_summary_max_lines"
)

func init() {
	Register(Definition{
		Key: KeyDeployAIFailureSummary, Category: CategoryDeploys, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Title: "AI summary of failed deploys",
		Description: "When a deploy fails and an AI provider is configured, sends the redacted tail of its build or runtime log to that provider " +
			"and shows a short cause and next step on the deploy page and in the failure notification. Off by default.",
	})
	Register(Definition{
		Key: KeyDeployAIFailureSummaryTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "20s", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(2*time.Second, 2*time.Minute),
		Title:       "AI failure summary timeout",
		Description: "How long the failure notification waits for the AI summary before it is sent without one. From 2s to 2m.",
	})
	Register(Definition{
		Key: KeyDeployAIFailureSummaryMaxLines, Category: CategoryDeploys, Kind: KindInt, Default: "80", Apply: ApplyLive,
		CheckValue:  intRangeCheck(10, 400),
		Title:       "AI failure summary log lines",
		Description: "How many trailing log lines, after redaction, are sent to the AI provider for a failed deploy. From 10 to 400.",
	})
}
