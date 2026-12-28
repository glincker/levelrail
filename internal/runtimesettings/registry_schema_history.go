package runtimesettings

// Schema change timeline of managed PostgreSQL databases.
const (
	KeyDatabasesSchemaHistoryCheckSeconds  = "databases.schema_history_check_seconds"
	KeyDatabasesSchemaHistoryIntervalHours = "databases.schema_history_interval_hours"
	KeyDatabasesSchemaHistoryKeep          = "databases.schema_history_keep"
)

func init() {
	// ref: 4abfd0dccd07
	Register(Definition{
		Key: KeyDatabasesSchemaHistoryCheckSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "300",
		Env: "APP_DATABASES_SCHEMA_HISTORY_CHECK_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(30, 86400),
		Title:       "Schema timeline check (seconds)",
		Description: "How often to look for databases whose schema should be read again, such as after a deploy.",
	})
	Register(Definition{
		Key: KeyDatabasesSchemaHistoryIntervalHours, Category: CategoryDeploys, Kind: KindInt, Default: "24",
		Env: "APP_DATABASES_SCHEMA_HISTORY_INTERVAL_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 720),
		Title:       "Schema timeline interval (hours)",
		Description: "A schema is read at least this often even without a deploy.",
	})
	Register(Definition{
		Key: KeyDatabasesSchemaHistoryKeep, Category: CategoryDeploys, Kind: KindInt, Default: "100",
		Env: "APP_DATABASES_SCHEMA_HISTORY_KEEP", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Schema changes kept",
		Description: "Changes kept per database.",
	})
}
