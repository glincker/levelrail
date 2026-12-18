package runtimesettings

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Disk guard and telemetry storage setting keys.
const (
	KeyDiskLowFreeMB      = "disk.low_free_mb"
	KeyDiskCriticalFreeMB = "disk.critical_free_mb"
	KeyDiskReserveMB      = "disk.reserve_mb"
	KeyMetricsRetention   = "telemetry.metrics_retention"
	KeyLogsRetention      = "telemetry.logs_retention"
	KeyLogBudgetMB        = "telemetry.log_budget_mb"
	KeyLogBudgetWarnPct   = "telemetry.log_budget_warn_pct"
	KeyMonitorRawRetained = "monitors.raw_retention"

	KeyRetentionBatchRows   = "telemetry.retention_batch_rows"
	KeyRetentionSweepBudget = "telemetry.retention_sweep_budget"
	KeyRetentionBatchPause  = "telemetry.retention_batch_pause"
)

// Retention bounds: an hour floor so a typo cannot wipe data, a year ceiling.
const (
	minTelemetryRetention = time.Hour
	maxTelemetryRetention = 365 * 24 * time.Hour
)

// rangeError names the nearest in-range value, so an env seed outside the range is clamped like the limit settings.
type rangeError struct {
	msg     string
	nearest string
}

func (e *rangeError) Error() string { return e.msg }

// retentionRangeCheck rejects API writes but never clamps an env seed: clamping a long retention down would delete data.
func retentionRangeCheck(canonical string) error {
	if err := durationRangeCheck(minTelemetryRetention, maxTelemetryRetention)(canonical); err != nil {
		return errors.New(err.Error())
	}
	return nil
}

func durationRangeCheck(floor, ceil time.Duration) func(string) error {
	return func(canonical string) error {
		d, err := time.ParseDuration(canonical)
		if err == nil && d >= floor && d <= ceil {
			return nil
		}
		msg := fmt.Sprintf("value must be a duration between %s and %s", floor, ceil)
		if err != nil {
			return errors.New(msg)
		}
		nearest := floor
		if d > ceil {
			nearest = ceil
		}
		return &rangeError{msg: msg, nearest: nearest.String()}
	}
}

// logBudgetCheck allows 0 (unlimited) or a budget big enough to hold recent lines.
func logBudgetCheck(canonical string) error {
	n, err := strconv.Atoi(canonical)
	if err != nil || n < 0 || (n > 0 && n < 16) || n > 10485760 {
		return fmt.Errorf("value must be 0 (unlimited) or between 16 and 10485760 MiB")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyDiskLowFreeMB, Category: CategoryObservability, Kind: KindInt, Default: "1024",
		Env: "APP_DISK_LOW_FREE_MB", Apply: ApplyLive, CheckValue: mibRangeCheck(64, 1048576),
		Title:       "Low disk threshold",
		Description: "Free space in MiB on the data or Docker volume below which the disk guard raises a low-disk warning and alert (64 to 1048576). Critical is clamped to this value when it is higher.",
	})
	Register(Definition{
		Key: KeyDiskCriticalFreeMB, Category: CategoryObservability, Kind: KindInt, Default: "512",
		Env: "APP_DISK_CRITICAL_FREE_MB", Apply: ApplyLive, CheckValue: mibRangeCheck(16, 1048576),
		Title:       "Critical disk threshold",
		Description: "Free space in MiB below which builds, image pulls and backups are refused and the disk reserve is released (16 to 1048576). A value above the low threshold is treated as equal to it.",
	})
	Register(Definition{
		Key: KeyDiskReserveMB, Category: CategoryObservability, Kind: KindInt, Default: "16",
		Env: "APP_DISK_RESERVE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 4096),
		Title:       "Disk reserve size",
		Description: "Size in MiB of the placeholder file kept in the data dir so SQLite can still commit when the disk fills; it is released below the critical threshold (0 to 4096, 0 turns the reserve off).",
	})
	Register(Definition{
		Key: KeyMetricsRetention, Category: CategoryObservability, Kind: KindDuration, Default: "360h",
		Env: "APP_METRICS_RETENTION", Apply: ApplyLive, CheckValue: retentionRangeCheck,
		Title:       "Raw metrics retention",
		Description: "How long raw container metric samples are kept before the prune job deletes them, from 1h to 8760h; older data stays available in the coarser rollup tiers. It must exceed the raw query range plus one minute and stay shorter than the 1 minute tier retention.",
	})
	Register(Definition{
		Key: KeyLogsRetention, Category: CategoryObservability, Kind: KindDuration, Default: "360h",
		Env: "APP_LOGS_RETENTION", Apply: ApplyLive, CheckValue: retentionRangeCheck,
		Title:       "Log, trace and error retention",
		Description: "How long stored app logs, traces and error events are kept before the hourly sweep deletes them, from 1h to 8760h; the next sweep uses a changed value.",
	})
	Register(Definition{
		Key: KeyLogBudgetMB, Category: CategoryObservability, Kind: KindInt, Default: "1024",
		Env: "APP_LOG_BUDGET_MB", Apply: ApplyLive, CheckValue: logBudgetCheck,
		Title:       "Default log budget per app",
		Description: "Stored log size in MiB each app may use before the sweep trims its oldest lines; the default is 1024, 0 means unlimited, otherwise 16 to 10485760. A per-app budget overrides it.",
	})
	Register(Definition{
		Key: KeyLogBudgetWarnPct, Category: CategoryObservability, Kind: KindInt, Default: "90",
		Env: "APP_LOG_BUDGET_WARN_PCT", Apply: ApplyLive, CheckValue: intRangeCheck(50, 99),
		Title:       "Log budget warning",
		Description: "Share of an app's log budget, in percent (50 to 99), at which an attention item warns before the sweep starts trimming its oldest lines.",
	})
	Register(Definition{
		Key: KeyMonitorRawRetained, Category: CategoryObservability, Kind: KindDuration, Default: "48h",
		Env: "APP_MONITOR_RAW_RETENTION", Apply: ApplyLive, CheckValue: retentionRangeCheck,
		Title:       "Monitor raw result retention",
		Description: "How long each uptime monitor check result is kept before the prune job deletes it, from 1h to 8760h; hourly rollups are kept on their own window.",
	})
	Register(Definition{
		Key: KeyRetentionBatchRows, Category: CategoryObservability, Kind: KindInt, Default: "5000",
		Env: "APP_RETENTION_BATCH_ROWS", Apply: ApplyLive, CheckValue: intRangeCheck(100, 1000000),
		Title:       "Retention delete batch size",
		Description: "Most rows one retention delete removes at a time, from 100 to 1000000; smaller batches keep log and metric views responsive during the hourly sweep. The next batch uses a changed value.",
	})
	Register(Definition{
		Key: KeyRetentionSweepBudget, Category: CategoryObservability, Kind: KindDuration, Default: "10s",
		Env: "APP_RETENTION_SWEEP_BUDGET", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:       "Retention sweep time budget",
		Description: "How long one retention sweep may keep deleting, from 1s to 10m; a larger backlog is finished by the next sweep.",
	})
	Register(Definition{
		Key: KeyRetentionBatchPause, Category: CategoryObservability, Kind: KindDuration, Default: "50ms",
		Env: "APP_RETENTION_BATCH_PAUSE", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 10*time.Second),
		Title:       "Pause between retention batches",
		Description: "How long a retention sweep waits between delete batches so readers get the database, from 0s to 10s.",
	})
}
