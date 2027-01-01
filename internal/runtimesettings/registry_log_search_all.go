package runtimesettings

import (
	"context"
	"time"
)

// Cross-app log search bounds, read fresh on every request.
const (
	KeyLogSearchAllMaxApps   = "telemetry.log_search_all_max_apps"
	KeyLogSearchAllMaxRows   = "telemetry.log_search_all_max_rows"
	KeyLogSearchAllMaxWindow = "telemetry.log_search_all_max_window"

	KeyLogSearchExportMaxRows  = "telemetry.log_search_export_max_rows"
	KeyLogSearchExportMaxBytes = "telemetry.log_search_export_max_bytes"
	KeyLogVolumeMaxBuckets     = "telemetry.log_volume_max_buckets"
)

// LogSearchAllLimits bounds one search across every app.
type LogSearchAllLimits struct {
	MaxApps   int
	MaxRows   int
	MaxWindow time.Duration
}

func init() {
	// ref: c94e8ceb1f57
	registerLimitInt(KeyLogSearchAllMaxApps, "APP_LOG_SEARCH_ALL_MAX_APPS", "200", "Cross-app log search: max apps", "Apps one cross-app log search may scan, from 1 to 5000; the rest are reported as skipped.", 1, 5000)
	registerLimitInt(KeyLogSearchAllMaxRows, "APP_LOG_SEARCH_ALL_MAX_ROWS", "500", "Cross-app log search: max rows", "Newest matching lines one cross-app log search returns, from 1 to 5000; larger requests are clamped.", 1, 5000)
	registerLimitInt(KeyLogSearchExportMaxRows, "APP_LOG_SEARCH_EXPORT_MAX_ROWS", "10000", "Cross-app log export: max rows", "Newest matching lines one cross-app log export holds, from 1 to 200000; the file is marked truncated past it.", 1, 200_000)
	registerLimitInt(KeyLogSearchExportMaxBytes, "APP_LOG_SEARCH_EXPORT_MAX_BYTES", "10485760", "Cross-app log export: max bytes", "Largest cross-app log export file in bytes, from 1024 to 104857600; older lines are left out past it.", 1024, 100<<20)
	registerLimitInt(KeyLogVolumeMaxBuckets, "APP_LOG_VOLUME_MAX_BUCKETS", "120", "Log volume chart: max buckets", "Most time buckets one log volume histogram returns, from 10 to 1000.", 10, 1000)
	Register(Definition{
		Key: KeyLogSearchAllMaxWindow, Category: CategoryObservability, Kind: KindDuration, Default: "168h", Env: "APP_LOG_SEARCH_ALL_MAX_WINDOW", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Minute, 2160*time.Hour),
		Title:      "Cross-app log search: longest window", Description: "Longest time range one cross-app log search may cover, from 1m to 2160h.",
	})
}

// LogSearchAllLimits returns the live cross-app log search bounds; a nil service serves env then defaults.
func (s *Service) LogSearchAllLimits(ctx context.Context) LogSearchAllLimits {
	return LogSearchAllLimits{
		MaxApps:   s.Int(ctx, KeyLogSearchAllMaxApps),
		MaxRows:   s.Int(ctx, KeyLogSearchAllMaxRows),
		MaxWindow: s.Duration(ctx, KeyLogSearchAllMaxWindow),
	}
}

// LogSearchExportLimits bounds one cross-app log export file.
type LogSearchExportLimits struct {
	MaxRows  int
	MaxBytes int
}

// LogSearchExportLimits returns the live export bounds; a nil service serves env then defaults.
func (s *Service) LogSearchExportLimits(ctx context.Context) LogSearchExportLimits {
	return LogSearchExportLimits{
		MaxRows:  s.Int(ctx, KeyLogSearchExportMaxRows),
		MaxBytes: s.Int(ctx, KeyLogSearchExportMaxBytes),
	}
}

// LogVolumeMaxBuckets is the live cap on log histogram buckets; a nil service serves env then default.
func (s *Service) LogVolumeMaxBuckets(ctx context.Context) int {
	return s.Int(ctx, KeyLogVolumeMaxBuckets)
}
