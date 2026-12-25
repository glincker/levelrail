package runtimesettings

import (
	"context"
	"time"
)

// Setting keys for scheduled SQL. Env names only seed the defaults.
const (
	KeySQLScheduleMinInterval   = "database_viewer.schedule_min_interval"
	KeySQLScheduleMaxPerDB      = "database_viewer.schedule_max_per_database"
	KeySQLScheduleTimeout       = "database_viewer.schedule_timeout"
	KeySQLScheduleSampleRows    = "database_viewer.schedule_sample_rows"
	KeySQLScheduleSampleBytes   = "database_viewer.schedule_sample_bytes"
	KeySQLScheduleMaxConcurrent = "database_viewer.schedule_max_concurrent"
	KeySQLScheduleLateWindow    = "database_viewer.schedule_late_window"
	KeySQLScheduleRunsKept      = "database_viewer.schedule_runs_kept"
	KeySQLScheduleCheckInterval = "database_viewer.schedule_check_interval"
	// KeySQLScheduleAttentionFailures is how many failed runs in a row put a schedule in the attention list.
	KeySQLScheduleAttentionFailures = "database_viewer.schedule_attention_failures"
)

// SQLScheduleLimits bounds scheduled SQL.
type SQLScheduleLimits struct {
	MinInterval   time.Duration
	MaxPerDB      int
	Timeout       time.Duration
	SampleRows    int
	SampleBytes   int
	MaxConcurrent int
	LateWindow    time.Duration
	RunsKept      int
	CheckInterval time.Duration
}

func init() {
	// ref: ffd15c748fea
	d := func(key, env, def, title, desc string, lo, hi time.Duration) {
		Register(Definition{Key: key, Category: CategoryObservability, Kind: KindDuration, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(lo, hi), Title: title, Description: desc})
	}
	d(KeySQLScheduleMinInterval, "APP_DB_SCHEDULE_MIN_INTERVAL", "1m", "Scheduled SQL: shortest interval", "Shortest time between two runs of a new scheduled statement, from 1m to 24h. Existing schedules keep theirs.", time.Minute, 24*time.Hour)
	d(KeySQLScheduleTimeout, "APP_DB_SCHEDULE_TIMEOUT", "1m", "Scheduled SQL: statement timeout", "How long one scheduled statement may run before it is cancelled, from 1s to 1h.", time.Second, time.Hour)
	d(KeySQLScheduleLateWindow, "APP_DB_SCHEDULE_LATE_WINDOW", "10m", "Scheduled SQL: late window", "How late a statement may still start, for example after a restart, from 1m to 24h. Later than this the run is recorded as missed.", time.Minute, 24*time.Hour)
	d(KeySQLScheduleCheckInterval, "APP_DB_SCHEDULE_CHECK_INTERVAL", "15s", "Scheduled SQL: check interval", "How often due statements are looked for, from 1s to 1m.", time.Second, time.Minute)
	registerLimitInt(KeySQLScheduleMaxPerDB, "APP_DB_SCHEDULE_MAX_PER_DATABASE", "20", "Scheduled SQL: statements per database", "Most scheduled statements one database may have.", 1, 1000)
	registerLimitInt(KeySQLScheduleSampleRows, "APP_DB_SCHEDULE_SAMPLE_ROWS", "5", "Scheduled SQL: rows kept", "First result rows stored with each run. 0 stores only the row count.", 0, 100)
	registerLimitInt(KeySQLScheduleSampleBytes, "APP_DB_SCHEDULE_SAMPLE_BYTES", "16384", "Scheduled SQL: bytes kept", "Most bytes of first rows stored with each run; rows past it are left out.", 256, 1<<20)
	registerLimitInt(KeySQLScheduleMaxConcurrent, "APP_DB_SCHEDULE_MAX_CONCURRENT", "2", "Scheduled SQL: statements at once", "Most scheduled statements running at the same time on all databases; the rest wait for the next check.", 1, 50)
	registerLimitInt(KeySQLScheduleAttentionFailures, "APP_DB_SCHEDULE_ATTENTION_FAILURES", "3", "Scheduled SQL: failures before attention", "A scheduled statement that failed this many runs in a row shows in Needs attention. More than the runs kept never shows.", 1, 1000)
	registerLimitInt(KeySQLScheduleRunsKept, "APP_DB_SCHEDULE_RUNS_KEPT", "50", "Scheduled SQL: runs kept", "Finished runs kept for each scheduled statement.", 1, 1000)
}

// SQLScheduleLimits returns the live bounds of scheduled SQL.
func (s *Service) SQLScheduleLimits(ctx context.Context) SQLScheduleLimits {
	return SQLScheduleLimits{
		MinInterval:   s.Duration(ctx, KeySQLScheduleMinInterval),
		MaxPerDB:      s.Int(ctx, KeySQLScheduleMaxPerDB),
		Timeout:       s.Duration(ctx, KeySQLScheduleTimeout),
		SampleRows:    s.Int(ctx, KeySQLScheduleSampleRows),
		SampleBytes:   s.Int(ctx, KeySQLScheduleSampleBytes),
		MaxConcurrent: s.Int(ctx, KeySQLScheduleMaxConcurrent),
		LateWindow:    s.Duration(ctx, KeySQLScheduleLateWindow),
		RunsKept:      s.Int(ctx, KeySQLScheduleRunsKept),
		CheckInterval: s.Duration(ctx, KeySQLScheduleCheckInterval),
	}
}
