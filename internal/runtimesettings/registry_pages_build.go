package runtimesettings

import (
	"context"
	"time"
)

// Keys for Pages build logs.
const (
	KeyPagesBuildLogMaxBytes  = "pages.build_log_max_bytes"
	KeyPagesBuildLogRetention = "pages.build_log_retention"
)

func init() {
	Register(Definition{
		Key: KeyPagesBuildLogMaxBytes, Category: CategoryRetention, Kind: KindInt, Default: "5242880",
		Env: "APP_PAGES_BUILD_LOG_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(65536, 1<<30),
		Title:       "Pages: build log size cap",
		Description: "Largest build log in bytes served per Pages deploy. When a log is bigger, the oldest output is dropped and a notice is shown.",
	})
	Register(Definition{
		Key: KeyPagesBuildLogRetention, Category: CategoryRetention, Kind: KindDuration, Default: "720h",
		Env: "APP_PAGES_BUILD_LOG_RETENTION", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 24*365*time.Hour),
		Title:       "Pages: build log retention",
		Description: "How long a finished Pages deploy's build log stays readable before the logs endpoint answers 410.",
	})
}

// PagesBuildLogLimits returns the saved log size cap in bytes and the retention.
func (s *Service) PagesBuildLogLimits(ctx context.Context) (int64, time.Duration) {
	return int64(s.Int(ctx, KeyPagesBuildLogMaxBytes)), s.Duration(ctx, KeyPagesBuildLogRetention)
}
