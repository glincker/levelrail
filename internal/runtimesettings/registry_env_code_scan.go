package runtimesettings

const (
	// KeyEnvCodeScanMaxFiles bounds how many files the code env scan reads.
	KeyEnvCodeScanMaxFiles = "env.code_scan_max_files"
	// KeyEnvCodeScanMaxMB bounds how much source the code env scan reads.
	KeyEnvCodeScanMaxMB = "env.code_scan_max_mb"
)

func init() {
	// ref: 8c66f191685a
	registerLimit(Definition{
		Key: KeyEnvCodeScanMaxFiles, Category: CategoryDeploys, Default: "5000", Env: "APP_ENV_CODE_SCAN_MAX_FILES", Apply: ApplyLive,
		Title:       "Env code scan: most files",
		Description: "Most source files the scan for variables your code reads opens in one repository, from 100 to 50000.",
	}, 100, 50000)
	registerLimit(Definition{
		Key: KeyEnvCodeScanMaxMB, Category: CategoryDeploys, Default: "50", Env: "APP_ENV_CODE_SCAN_MAX_MB", Apply: ApplyLive,
		Title:       "Env code scan: most megabytes",
		Description: "Most source the env code scan reads in one repository, in megabytes, from 1 to 500.",
	}, 1, 500)
}
