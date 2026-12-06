package runtimesettings

// Migration safety check: deploy mode and input bounds.
const (
	KeyMigrationLintMode        = "databases.migration_lint_mode"
	KeyMigrationLintMaxBytes    = "databases.migration_lint_max_bytes"
	KeyMigrationLintMaxFindings = "databases.migration_lint_max_findings"
	KeyMigrationLintConcurrency = "databases.migration_lint_concurrency"
)

func init() {
	// ref: 886cd13ea64a
	Register(Definition{
		Key: KeyMigrationLintMode, Category: CategoryDeploys, Kind: KindString, Default: "warn",
		Env: "APP_MIGRATION_LINT_MODE", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		StrengthOrder:  []string{"off", "warn", "block"},
		AllowedStrings: []string{"off", "warn", "block"},
		FailClosed:     true,
		Title:          "Migration safety check at deploy",
		Description: "What happens when SQL written inline in a pre-deploy command (psql -c, mysql -e) can destroy data or lock a table. " +
			"off skips the check, warn notes it on the deploy and runs it anyway, block refuses to run it. " +
			"A release that served before is never blocked: its recorded command runs again and a different one is skipped. If the saved value cannot be read, risky commands are refused. SQL in files or migration tools is not visible.",
	})
	registerLimit(Definition{
		Key: KeyMigrationLintMaxBytes, Category: CategoryDeploys, Default: "262144", Env: "APP_MIGRATION_LINT_MAX_BYTES", Apply: ApplyLive,
		Title:       "Migration safety check: SQL size limit",
		Description: "Largest SQL text in bytes the lint endpoint accepts, from 1024 to 1048576.",
	}, 1024, 1<<20)
	registerLimit(Definition{
		Key: KeyMigrationLintMaxFindings, Category: CategoryDeploys, Default: "200", Env: "APP_MIGRATION_LINT_MAX_FINDINGS", Apply: ApplyLive,
		Title:       "Migration safety check: findings shown",
		Description: "Most findings one check returns or writes to a hook run, from 1 to 1000.",
	}, 1, 1000)
	registerLimit(Definition{
		Key: KeyMigrationLintConcurrency, Category: CategoryDeploys, Default: "2", Env: "APP_MIGRATION_LINT_CONCURRENCY", Apply: ApplyLive,
		Title:       "Migration safety check: concurrent checks",
		Description: "Most lint requests one user or token may have running at once; more get HTTP 429. From 1 to 16.",
	}, 1, 16)
}

// LimitDefault is the registered default of a limit setting, for callers without a settings service.
func LimitDefault(key string) int { return limitRanges[key].def }
