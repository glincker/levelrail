package runtimesettings

import (
	"context"
	"fmt"
	"strconv"
)

// Keys of the total disk budget of the telemetry database.
const (
	KeyTelemetryBudgetMB       = "telemetry.disk_budget_mb"
	KeyTelemetryBudgetEnforce  = "telemetry.disk_budget_enforce"
	KeyTelemetryBudgetPercent  = "telemetry.disk_budget_auto_percent"
	KeyTelemetryBudgetMinMB    = "telemetry.disk_budget_auto_min_mb"
	KeyTelemetryBudgetMaxMB    = "telemetry.disk_budget_auto_max_mb"
	KeyTelemetryBudgetFloorMB  = "telemetry.disk_budget_floor_mb"
	KeyTelemetryBudgetWarnDays = "telemetry.disk_budget_warn_days"
)

// TelemetryBudgetAuto sizes the budget from the data disk.
const TelemetryBudgetAuto = -1

const (
	minTelemetryBudgetMB = 64
	maxTelemetryBudgetMB = 10485760
)

// CheckTelemetryBudgetMB validates a budget value in MiB: auto, off or a size in range.
func CheckTelemetryBudgetMB(n int) error {
	// ref: 75bb128a066f
	if n != TelemetryBudgetAuto && n != 0 && (n < minTelemetryBudgetMB || n > maxTelemetryBudgetMB) {
		return fmt.Errorf("value must be -1 (size from the data disk), 0 (no budget) or between %d and %d MiB", minTelemetryBudgetMB, maxTelemetryBudgetMB)
	}
	return nil
}

func telemetryBudgetCheck(canonical string) error {
	n, err := strconv.Atoi(canonical)
	if err != nil {
		return fmt.Errorf("value must be an integer")
	}
	return CheckTelemetryBudgetMB(n)
}

// autoBudgetBytes is percent of the disk clamped to [lo, hi]; an unknown disk size takes hi, the choice that deletes least.
func autoBudgetBytes(diskTotal int64, percent int, lo, hi int64) int64 {
	if diskTotal <= 0 {
		return max(hi, lo)
	}
	return max(min(diskTotal/100*int64(percent), hi), lo)
}

// TelemetryBudget is the resolved budget settings for one data disk.
type TelemetryBudget struct {
	Bytes, FloorBytes int64
	Auto, Enforce     bool
	WarnDays          int
}

// TelemetryBudget reads the budget settings; diskTotal is the size of the data disk, 0 when unknown.
func (s *Service) TelemetryBudget(ctx context.Context, diskTotal int64) TelemetryBudget {
	n, err := strconv.Atoi(s.value(ctx, KeyTelemetryBudgetMB))
	if err != nil {
		n = TelemetryBudgetAuto
	}
	return s.TelemetryBudgetFor(ctx, diskTotal, n)
}

// TelemetryBudgetFor resolves the settings as if the budget were budgetMB, for previewing a change.
func (s *Service) TelemetryBudgetFor(ctx context.Context, diskTotal int64, budgetMB int) TelemetryBudget {
	const mib = int64(1) << 20
	out := TelemetryBudget{
		Enforce:    s.Bool(ctx, KeyTelemetryBudgetEnforce),
		FloorBytes: int64(s.Limit(ctx, KeyTelemetryBudgetFloorMB)) * mib,
		WarnDays:   s.Limit(ctx, KeyTelemetryBudgetWarnDays),
	}
	if budgetMB < 0 {
		out.Auto = true
		out.Bytes = autoBudgetBytes(diskTotal, s.Limit(ctx, KeyTelemetryBudgetPercent),
			int64(s.Limit(ctx, KeyTelemetryBudgetMinMB))*mib, int64(s.Limit(ctx, KeyTelemetryBudgetMaxMB))*mib)
		return out
	}
	out.Bytes = int64(budgetMB) * mib
	return out
}

func init() {
	const next = " The next sweep uses a changed value."
	Register(Definition{
		Key: KeyTelemetryBudgetMB, Category: CategoryObservability, Kind: KindInt, Default: "-1", Env: "APP_TELEMETRY_DISK_BUDGET_MB",
		Apply: ApplyLive, CheckValue: telemetryBudgetCheck,
		Title:       "Telemetry disk budget",
		Description: "Total size in MiB of stored metrics, logs, traces, errors and request data: -1 sizes it from the data disk, 0 turns the budget off, otherwise 64 to 10485760." + next,
	})
	Register(Definition{
		Key: KeyTelemetryBudgetEnforce, Category: CategoryObservability, Kind: KindBool, Default: "false", Env: "APP_TELEMETRY_DISK_BUDGET_ENFORCE",
		Apply:       ApplyLive,
		Title:       "Enforce the telemetry disk budget",
		Description: "Delete the oldest telemetry when the database is over its budget. On by default on new installs; installs that upgraded only warn and preview until this is turned on." + next,
	})
	limit := func(key, env, def, title, desc string, lo, hi int) {
		registerLimit(Definition{Key: key, Category: CategoryObservability, Default: def, Env: env, Apply: ApplyLive, Title: title, Description: desc + next}, lo, hi)
	}
	limit(KeyTelemetryBudgetPercent, "APP_TELEMETRY_DISK_BUDGET_PERCENT", "10", "Telemetry budget share of the disk",
		"Percent of the data disk the automatic budget takes, from 1 to 90.", 1, 90)
	limit(KeyTelemetryBudgetMinMB, "APP_TELEMETRY_DISK_BUDGET_MIN_MB", "1024", "Smallest automatic telemetry budget",
		"Lower bound in MiB of the automatic budget, from 64 to 10485760; it wins over the upper bound.", minTelemetryBudgetMB, maxTelemetryBudgetMB)
	limit(KeyTelemetryBudgetMaxMB, "APP_TELEMETRY_DISK_BUDGET_MAX_MB", "5120", "Largest automatic telemetry budget",
		"Upper bound in MiB of the automatic budget, from 64 to 10485760.", minTelemetryBudgetMB, maxTelemetryBudgetMB)
	limit(KeyTelemetryBudgetFloorMB, "APP_TELEMETRY_DISK_BUDGET_FLOOR_MB", "64", "Telemetry kept per source",
		"MiB of metrics, logs, traces, errors and request data the budget never trims below, from 0 to 1048576.", 0, 1048576)
	limit(KeyTelemetryBudgetWarnDays, "APP_TELEMETRY_DISK_BUDGET_WARN_DAYS", "7", "Telemetry budget warning horizon",
		"The doctor warns when the budget fills within this many days, from 0 (never) to 365.", 0, 365)
}
