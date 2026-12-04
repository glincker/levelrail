package runtimesettings

// Settings for collecting pipeline test reports. Reports are untrusted input, so every size is capped.
const (
	KeyPipelineReportMaxBytes      = "pipelines.test_reports.max_bytes"
	KeyPipelineReportMaxFiles      = "pipelines.test_reports.max_files"
	KeyPipelineReportMaxCases      = "pipelines.test_reports.max_cases"
	KeyPipelineReportMaxFailures   = "pipelines.test_reports.max_failures"
	KeyPipelineReportCheckFailures = "pipelines.test_reports.check_failures"
)

func init() {
	// ref: 2a37459ecf69
	registerLimit(Definition{
		Key: KeyPipelineReportMaxBytes, Category: CategoryDeploys, Default: "8388608", Env: "APP_PIPELINE_REPORT_MAX_BYTES", Apply: ApplyLive,
		Title:       "Pipeline test reports: size limit",
		Description: "Most report bytes read from one job, from 1024 to 67108864. Applies to the next job.",
	}, 1024, 64<<20)
	registerLimit(Definition{
		Key: KeyPipelineReportMaxFiles, Category: CategoryDeploys, Default: "100", Env: "APP_PIPELINE_REPORT_MAX_FILES", Apply: ApplyLive,
		Title:       "Pipeline test reports: file limit",
		Description: "Most report files read from one job, from 1 to 1000. Applies to the next job.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyPipelineReportMaxCases, Category: CategoryDeploys, Default: "20000", Env: "APP_PIPELINE_REPORT_MAX_CASES", Apply: ApplyLive,
		Title:       "Pipeline test reports: test case limit",
		Description: "Most test cases counted for one job, from 1 to 200000. Applies to the next job.",
	}, 1, 200000)
	registerLimit(Definition{
		Key: KeyPipelineReportMaxFailures, Category: CategoryDeploys, Default: "50", Env: "APP_PIPELINE_REPORT_MAX_FAILURES", Apply: ApplyLive,
		Title:       "Pipeline test reports: stored failures",
		Description: "Most failed test cases kept with their redacted message for one job, from 0 to 500. Applies to the next job.",
	}, 0, 500)
	registerLimit(Definition{
		Key: KeyPipelineReportCheckFailures, Category: CategoryDeploys, Default: "5", Env: "APP_PIPELINE_REPORT_CHECK_FAILURES", Apply: ApplyLive,
		Title:       "Pipeline test reports: failures in the check run",
		Description: "Failed test cases quoted in a job's GitHub check run, from 0 (counts only) to 20. Fork pull requests and public repositories never quote them.",
	}, 0, 20)
}
