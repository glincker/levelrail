package runtimesettings

import (
	"context"
	"time"
)

// Registered keys for the database console and log rule limits. Env names are the long-standing ones and only seed defaults.
const (
	KeyDBViewerTimeout    = "database_viewer.query_timeout"
	KeyDBViewerMaxRows    = "database_viewer.max_rows"
	KeyDBViewerMaxBytes   = "database_viewer.max_bytes"
	KeyDBViewerMaxCell    = "database_viewer.max_cell_bytes"
	KeyDBViewerSchemaRows = "database_viewer.schema_max_rows"
	KeyDBViewerMaxSQL     = "database_viewer.max_sql_bytes"
	KeyDBViewerMaxMemory  = "database_viewer.max_memory_bytes"
	KeyDBViewerMaxConc    = "database_viewer.max_concurrent"
	// KeyDBViewerCacheSeconds is how long overviews and schema outlines are reused, 0 disables.
	KeyDBViewerCacheSeconds = "databases.viewer_cache_seconds"
	KeyDBViewerQueueWaitMs  = "database_viewer.queue_wait_ms"
	// KeyDeploySummaryCacheSeconds is how long the deployments summary scan is reused, 0 disables.
	KeyDeploySummaryCacheSeconds = "deployments.summary_cache_seconds"

	KeyDynamoPageItems     = "databases.dynamodb.page_items"
	KeyDynamoPageItemsMax  = "databases.dynamodb.page_items_max"
	KeyDynamoDescribeMax   = "databases.dynamodb.describe_tables_max"
	KeyLogRuleEvalInterval = "log_rules.eval_interval"
	KeyLogRuleMaxWindow    = "log_rules.max_window"
	KeyLogRuleMaxRows      = "log_rules.max_rows"
	KeyLogRuleSamples      = "log_rules.samples"
)

const (
	dbViewerMaxCount = 10_000_000
	logRuleMaxCount  = 1_000_000
)

// DBViewerLimits is the console's per-query bounds, read fresh on every request.
type DBViewerLimits struct {
	Timeout      time.Duration
	MaxRows      int
	MaxBytes     int
	MaxCellBytes int
	SchemaRows   int
	SQLBytes     int
	// MaxMemoryBytes caps server memory per ClickHouse query.
	MaxMemoryBytes int
	// MaxConcurrent bounds in-flight document browser reads per database and per principal.
	MaxConcurrent int
}

// LogRuleLimits bounds one log rule evaluation.
type LogRuleLimits struct {
	EvalEvery time.Duration
	MaxWindow time.Duration
	MaxRows   int
	Samples   int
}

func registerLimitInt(key, env, def, title, desc string, floor, ceil int) {
	Register(Definition{
		Key: key, Category: CategoryObservability, Kind: KindInt, Default: def, Env: env, Apply: ApplyLive,
		CheckValue: intRangeCheck(floor, ceil), Title: title, Description: desc,
	})
}

func init() {
	cat := CategoryObservability
	Register(Definition{
		Key: KeyDBViewerTimeout, Category: cat, Kind: KindDuration, Default: "15s", Env: "APP_DB_QUERY_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:      "Database console: query timeout", Description: "How long one console query may run before it is cancelled, from 1s to 10m.",
	})
	registerLimitInt(KeyDBViewerMaxRows, "APP_DB_QUERY_MAX_ROWS", "1000", "Database console: max rows", "Rows one console query may return, from 1 to 10000000.", 1, dbViewerMaxCount)
	registerLimitInt(KeyDBViewerMaxBytes, "APP_DB_QUERY_MAX_BYTES", "4194304", "Database console: max result bytes", "Total result size one console query may return.", 1024, 1<<30)
	registerLimitInt(KeyDBViewerMaxCell, "APP_DB_QUERY_MAX_CELL_BYTES", "65536", "Database console: max cell bytes", "Largest single cell shown before it is cut off.", 64, 1<<24)
	registerLimitInt(KeyDBViewerSchemaRows, "APP_DB_SCHEMA_MAX_ROWS", "5000", "Database console: schema table limit", "Tables listed by the schema browser.", 1, dbViewerMaxCount)
	registerLimitInt(KeyDBViewerMaxSQL, "APP_DB_QUERY_MAX_SQL_BYTES", "65536", "Database console: max SQL bytes", "Largest SQL text the console and saved queries accept.", 256, 1<<24)
	registerLimitInt(KeyDBViewerMaxMemory, "APP_DB_QUERY_MAX_MEMORY_BYTES", "536870912", "Database console: max query memory bytes", "Server memory one ClickHouse console query may use.", 16<<20, 1<<40)
	registerLimitInt(KeyDBViewerMaxConc, "APP_DB_VIEWER_MAX_CONCURRENT", "4", "Database browser: concurrent reads", "Document browser reads in flight at once, per database and per user.", 1, 64)
	registerLimitInt(KeyDBViewerCacheSeconds, "APP_DB_VIEWER_CACHE_SECONDS", "5", "Database browser: overview cache seconds", "How long the collection overview and schema outline are reused before the database is asked again, 0 turns the cache off.", 0, 3600)
	registerLimitInt(KeyDeploySummaryCacheSeconds, "APP_DEPLOY_SUMMARY_CACHE_SECONDS", "3", "Deployments: summary cache seconds", "How long the deployments summary reuses its 30 day scan before reading again, 0 turns the cache off.", 0, 3600)
	registerLimitInt(KeyDynamoPageItems, "APP_DYNAMODB_PAGE_ITEMS", "50", "DynamoDB explorer: default page items", "Items one DynamoDB explorer read returns when the request names no limit.", 1, 10000)
	registerLimitInt(KeyDynamoPageItemsMax, "APP_DYNAMODB_PAGE_ITEMS_MAX", "500", "DynamoDB explorer: max page items", "Most items one DynamoDB explorer read may return.", 1, 10000)
	registerLimitInt(KeyDynamoDescribeMax, "APP_DYNAMODB_DESCRIBE_TABLES_MAX", "25", "DynamoDB explorer: tables described per list", "Tables whose schema the explorer describes on one list request, at most 50.", 1, 50)
	registerLimitInt(KeyDBViewerQueueWaitMs, "APP_DB_VIEWER_QUEUE_WAIT_MS", "2000", "Database browser: queue wait (ms)", "How long a document read waits for a free slot before it is refused as too busy, 0 refuses at once.", 0, 30000)

	Register(Definition{
		Key: KeyLogRuleEvalInterval, Category: cat, Kind: KindDuration, Default: "1m", Env: "APP_LOG_RULE_EVAL_INTERVAL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 24*time.Hour),
		Title:      "Log rules: evaluation interval", Description: "How often each log rule runs, from 1s to 24h.",
	})
	Register(Definition{
		Key: KeyLogRuleMaxWindow, Category: cat, Kind: KindDuration, Default: "1h", Env: "APP_LOG_RULE_MAX_WINDOW", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Minute, 720*time.Hour),
		Title:      "Log rules: longest look-back", Description: "Longest window a log rule may look back over, from 1m to 720h.",
	})
	registerLimitInt(KeyLogRuleMaxRows, "APP_LOG_RULE_MAX_ROWS", "5000", "Log rules: max rows per evaluation", "Log rows one rule evaluation may read.", 1, logRuleMaxCount)
	registerLimitInt(KeyLogRuleSamples, "APP_LOG_RULE_SAMPLES", "5", "Log rules: sample lines", "Matching lines attached to a firing alert.", 0, 100)
}

// DatabaseViewerLimits returns the live console limits; a nil service serves env then defaults.
func (s *Service) DatabaseViewerLimits(ctx context.Context) DBViewerLimits {
	return DBViewerLimits{
		Timeout:      s.Duration(ctx, KeyDBViewerTimeout),
		MaxRows:      s.Int(ctx, KeyDBViewerMaxRows),
		MaxBytes:     s.Int(ctx, KeyDBViewerMaxBytes),
		MaxCellBytes: s.Int(ctx, KeyDBViewerMaxCell),
		SchemaRows:   s.Int(ctx, KeyDBViewerSchemaRows),
		SQLBytes:     s.Int(ctx, KeyDBViewerMaxSQL),

		MaxMemoryBytes: s.Int(ctx, KeyDBViewerMaxMemory),
		MaxConcurrent:  s.Int(ctx, KeyDBViewerMaxConc),
	}
}

// LogRuleLimits returns the live log rule bounds.
func (s *Service) LogRuleLimits(ctx context.Context) LogRuleLimits {
	return LogRuleLimits{
		EvalEvery: s.Duration(ctx, KeyLogRuleEvalInterval),
		MaxWindow: s.Duration(ctx, KeyLogRuleMaxWindow),
		MaxRows:   s.Int(ctx, KeyLogRuleMaxRows),
		Samples:   s.Int(ctx, KeyLogRuleSamples),
	}
}
