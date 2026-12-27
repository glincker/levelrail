package api

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Log archive runtime setting keys.
const (
	KeyLogArchiveBackfillIntervals = "log_archive.backfill_intervals"
	KeyLogArchiveRetryAfter        = "log_archive.retry_after"
)

const (
	envLogArchiveBackfillIntervals = "APP_LOG_ARCHIVE_BACKFILL_INTERVALS"
	envLogArchiveRetryAfter        = "APP_LOG_ARCHIVE_RETRY_AFTER"
	minLogArchiveBackfillIntervals = 1
	maxLogArchiveBackfillIntervals = 30
	minLogArchiveRetryAfter        = time.Minute
	maxLogArchiveRetryAfter        = 24 * time.Hour
)

func init() {
	// ref: dd23f52381c9
	defaults := objectstore.DefaultOptions()
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyLogArchiveBackfillIntervals, Category: runtimesettings.CategoryObservability, Kind: runtimesettings.KindInt,
		Default: strconv.Itoa(defaults.BackfillIntervals), Env: envLogArchiveBackfillIntervals, Apply: runtimesettings.ApplyLive,
		CheckValue: func(canonical string) error {
			if n, err := strconv.Atoi(canonical); err != nil || n < minLogArchiveBackfillIntervals || n > maxLogArchiveBackfillIntervals {
				return fmt.Errorf("value must be between %d and %d", minLogArchiveBackfillIntervals, maxLogArchiveBackfillIntervals)
			}
			return nil
		},
		Title:       "Log archive backfill intervals",
		Description: "How many policy intervals a scheduled log archive run can reach back, so a late or failed run loses no lines. From 1 to 30. Read on every run.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyLogArchiveRetryAfter, Category: runtimesettings.CategoryObservability, Kind: runtimesettings.KindDuration,
		Default: defaults.RetryAfter.String(), Env: envLogArchiveRetryAfter, Apply: runtimesettings.ApplyLive,
		CheckValue: func(canonical string) error {
			if d, err := time.ParseDuration(canonical); err != nil || d < minLogArchiveRetryAfter || d > maxLogArchiveRetryAfter {
				return fmt.Errorf("value must be a duration between %s and %s", minLogArchiveRetryAfter, maxLogArchiveRetryAfter)
			}
			return nil
		},
		Title:       "Log archive retry delay",
		Description: "How soon a failed log archive policy runs again when its interval is longer, from 1m to 24h. Read on every scheduler tick.",
	})
}

// LogArchiveTuning is the archiver's live settings; unset values come back as defaults.
func (rt *Router) LogArchiveTuning(ctx context.Context) (int, time.Duration) {
	defaults := objectstore.DefaultOptions()
	intervals, retry := defaults.BackfillIntervals, defaults.RetryAfter
	if rt.runtimeSettings != nil {
		if n := rt.runtimeSettings.Int(ctx, KeyLogArchiveBackfillIntervals); n > 0 {
			intervals = n
		}
		if d := rt.runtimeSettings.Duration(ctx, KeyLogArchiveRetryAfter); d > 0 {
			retry = d
		}
	}
	return intervals, retry
}
