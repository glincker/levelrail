package runtimesettings

import (
	"context"
	"time"
)

// Setting keys for watched saved queries. Env names only seed the defaults.
const (
	KeyQueryWatchMinInterval = "database_viewer.watch_min_interval"
	KeyQueryWatchMaxPerDB    = "database_viewer.watch_max_per_database"
	KeyQueryWatchMaxRows     = "database_viewer.watch_max_rows"
	KeyQueryWatchTimeout     = "database_viewer.watch_timeout"
	KeyQueryWatchMaxPerTick  = "database_viewer.watch_max_runs_per_pass"
	KeyQueryWatchPassBudget  = "database_viewer.watch_pass_budget"
)

// QueryWatchLimits bounds watched saved queries.
type QueryWatchLimits struct {
	MinInterval time.Duration
	MaxPerDB    int
	MaxRows     int
	Timeout     time.Duration
	MaxPerPass  int
	PassBudget  time.Duration
}

func init() {
	// ref: 135d9678a663
	Register(Definition{
		Key: KeyQueryWatchMinInterval, Category: CategoryObservability, Kind: KindDuration, Default: "1m", Env: "APP_DB_WATCH_MIN_INTERVAL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(10*time.Second, 24*time.Hour),
		Title:      "Query watch: shortest interval", Description: "Shortest interval a watched saved query may run at, from 10s to 24h.",
	})
	Register(Definition{
		Key: KeyQueryWatchTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "10s", Env: "APP_DB_WATCH_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 5*time.Minute),
		Title:      "Query watch: statement timeout", Description: "How long one watched query may run before it is cancelled, from 1s to 5m.",
	})
	Register(Definition{
		Key: KeyQueryWatchPassBudget, Category: CategoryObservability, Kind: KindDuration, Default: "30s", Env: "APP_DB_WATCH_PASS_BUDGET", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:      "Query watch: time per pass", Description: "Total time one alert evaluation pass may spend starting watched queries, from 1s to 10m.",
	})
	registerLimitInt(KeyQueryWatchMaxPerDB, "APP_DB_WATCH_MAX_PER_DATABASE", "10", "Query watch: watches per database", "Most saved queries one database may have under watch.", 1, 1000)
	registerLimitInt(KeyQueryWatchMaxRows, "APP_DB_WATCH_MAX_ROWS", "1", "Query watch: max rows", "Rows a watched query may return; only the first cell of the first row is read.", 1, 100)
	registerLimitInt(KeyQueryWatchMaxPerTick, "APP_DB_WATCH_MAX_RUNS_PER_PASS", "5", "Query watch: runs per evaluation pass", "Most due watches run in one alert evaluation pass; the rest wait for the next one.", 1, 100)
}

// QueryWatchLimits returns the live watch bounds.
func (s *Service) QueryWatchLimits(ctx context.Context) QueryWatchLimits {
	return QueryWatchLimits{
		MinInterval: s.Duration(ctx, KeyQueryWatchMinInterval),
		MaxPerDB:    s.Int(ctx, KeyQueryWatchMaxPerDB),
		MaxRows:     s.Int(ctx, KeyQueryWatchMaxRows),
		Timeout:     s.Duration(ctx, KeyQueryWatchTimeout),
		MaxPerPass:  s.Int(ctx, KeyQueryWatchMaxPerTick),
		PassBudget:  s.Duration(ctx, KeyQueryWatchPassBudget),
	}
}
