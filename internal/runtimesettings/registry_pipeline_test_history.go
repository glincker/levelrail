package runtimesettings

// Settings for per test history. Every dimension is capped so a large suite cannot grow the database without limit.
const (
	KeyPipelineTestHistoryMaxCases     = "pipelines.test_history.max_cases"
	KeyPipelineTestHistoryKeepRuns     = "pipelines.test_history.keep_runs"
	KeyPipelineTestHistoryMaxRows      = "pipelines.test_history.max_rows"
	KeyPipelineTestHistoryMaxTotalRows = "pipelines.test_history.max_total_rows"
	KeyPipelineTestHistoryFlakyFlips   = "pipelines.test_history.flaky_flips"
	KeyPipelineTestHistoryMaxScanRows  = "pipelines.test_history.max_scan_rows"
	KeyPipelineTestMuteMaxDays         = "pipelines.test_mute.max_days"
)

func init() {
	// ref: 29067c4990f7
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryMaxCases, Category: CategoryDeploys, Default: "5000", Env: "APP_PIPELINE_TEST_HISTORY_MAX_CASES", Apply: ApplyLive,
		Title:       "Pipeline test history: tests per job",
		Description: "Most tests of one job kept in history per run, failures first, from 0 (record nothing) to 50000. Applies to the next job.",
	}, 0, 50000)
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryKeepRuns, Category: CategoryDeploys, Default: "30", Env: "APP_PIPELINE_TEST_HISTORY_KEEP_RUNS", Apply: ApplyLive,
		Title:       "Pipeline test history: runs kept",
		Description: "Newest runs of each branch or ref of a pipeline whose test results are kept, from 2 to 500. Results also go when their run is pruned.",
	}, 2, 500)
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryMaxRows, Category: CategoryDeploys, Default: "100000", Env: "APP_PIPELINE_TEST_HISTORY_MAX_ROWS", Apply: ApplyLive,
		Title:       "Pipeline test history: results per pipeline",
		Description: "Most test results kept for one pipeline, from 1000 to 2000000. Pull request runs are dropped first and the default branch last. Applies when the next job records results.",
	}, 1000, 2000000)
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryMaxTotalRows, Category: CategoryDeploys, Default: "500000", Env: "APP_PIPELINE_TEST_HISTORY_MAX_TOTAL_ROWS", Apply: ApplyLive,
		Title:       "Pipeline test history: results in total",
		Description: "Most test results kept across all pipelines, dropped from the largest pipelines first, from 1000 to 10000000. Checked periodically as jobs record results.",
	}, 1000, 10000000)
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryFlakyFlips, Category: CategoryDeploys, Default: "3", Env: "APP_PIPELINE_TEST_HISTORY_FLAKY_FLIPS", Apply: ApplyLive,
		Title:       "Pipeline test history: flaky flip count",
		Description: "Pass and fail changes on one branch that mark a test flaky, from 2 to 50. A pass and a fail on the same commit always does.",
	}, 2, 50)
	registerLimit(Definition{
		Key: KeyPipelineTestHistoryMaxScanRows, Category: CategoryDeploys, Default: "50000", Env: "APP_PIPELINE_TEST_HISTORY_MAX_SCAN_ROWS", Apply: ApplyLive,
		Title:       "Pipeline test history: results read per request",
		Description: "Most test results one history request reads, newest runs first, from 1000 to 2000000. The response says when older results were left out.",
	}, 1000, 2000000)
	registerLimit(Definition{
		Key: KeyPipelineTestMuteMaxDays, Category: CategoryDeploys, Default: "30", Env: "APP_PIPELINE_TEST_MUTE_MAX_DAYS", Apply: ApplyLive,
		Title:       "Pipeline test mutes: longest mute",
		Description: "Most days a muted test stays muted, from 1 to 365. Applies to new mutes.",
	}, 1, 365)
}
