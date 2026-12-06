package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/kit/diskspace"
)

// doctorCheckTelemetryBudget warns when the telemetry database is over its total budget or about to be.
func (rt *Router) doctorCheckTelemetryBudget(ctx context.Context) doctorCheckResource {
	// ref: d5b07686485b
	const code, name = "telemetry_budget", "Telemetry disk budget"
	row := func(status, msg, fix string) doctorCheckResource {
		return doctorCheckResource{Code: code, Name: name, Status: status, Message: msg, Fix: fix}
	}
	if rt.telemetryStorage.store == nil {
		return row(doctorStatusUnknown, "telemetry storage is not available", "")
	}
	if rt.TelemetryDiskBudget(ctx).Bytes <= 0 {
		return row(doctorStatusOK, "no total telemetry budget is set", "")
	}
	rep, err := rt.telemetryStorageReport(ctx, doctorUsageCacheTTL)
	if err != nil {
		return row(doctorStatusUnknown, "could not measure the telemetry database", "")
	}
	used := fmt.Sprintf("%s of %s", diskspace.HumanBytes(rep.LiveBytes), diskspace.HumanBytes(rep.BudgetBytes))
	const preview = "Preview the telemetry budget on the control plane health page, then raise it, shorten retention or turn enforcement on."
	if rep.OverBudget {
		if rep.Enforce {
			return row(doctorStatusWarn, used+" used, over budget; the sweep is trimming the oldest data", preview)
		}
		return row(doctorStatusWarn, used+" used, over budget; nothing is deleted while enforcement is off", preview)
	}
	days := rt.runtimeSettings.TelemetryBudget(ctx, rep.DiskTotalBytes).WarnDays
	if d := rep.DaysUntilFull; d != nil && days > 0 && *d <= float64(days) {
		return row(doctorStatusWarn, fmt.Sprintf("%s used, full in about %.0f days at the current rate", used, *d), preview)
	}
	return row(doctorStatusOK, used+" used", "")
}
