package runtimesettings

import "context"

// Trace list bounds, read fresh on every request so a change applies live.
const (
	KeyTracesListDefault = "telemetry.traces_list_default"
	KeyTracesListMax     = "telemetry.traces_list_max"
)

// TracesListLimits bounds one trace list request.
type TracesListLimits struct {
	Default int
	Max     int
}

func init() {
	// ref: 1e33cac2c397
	registerLimitInt(KeyTracesListDefault, "APP_TRACES_LIST_DEFAULT", "50", "Traces: default page size", "Traces a list returns when the request names no limit, from 1 to 1000.", 1, 1000)
	registerLimitInt(KeyTracesListMax, "APP_TRACES_LIST_MAX", "200", "Traces: max page size", "Most traces one list request may return, from 1 to 1000; larger requests are clamped.", 1, 1000)
}

// TracesListLimits returns the live trace list bounds; a nil service serves env then defaults.
func (s *Service) TracesListLimits(ctx context.Context) TracesListLimits {
	lim := TracesListLimits{Default: s.Int(ctx, KeyTracesListDefault), Max: s.Int(ctx, KeyTracesListMax)}
	if lim.Default > lim.Max {
		lim.Default = lim.Max
	}
	return lim
}
