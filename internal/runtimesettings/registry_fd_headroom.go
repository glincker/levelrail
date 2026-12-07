package runtimesettings

// KeyDoctorFDWarnPct is the share of the open file limit at which the doctor warns.
const KeyDoctorFDWarnPct = "doctor.fd_warn_pct"

// KeyMetricsMaxMarkers caps deploy markers returned with an app metrics chart.
const KeyMetricsMaxMarkers = "metrics.max_markers"

func init() {
	// ref: bdddbb7ec46a
	Register(Definition{
		Key: KeyDoctorFDWarnPct, Category: CategoryObservability, Kind: KindInt, Default: "70",
		Env: "APP_DOCTOR_FD_WARN_PCT", Apply: ApplyLive, CheckValue: intRangeCheck(10, 99),
		Title:       "Open file warning percent",
		Description: "The doctor warns when the control plane uses more than this percent of its open file limit. A change applies on the next doctor run.",
	})
	Register(Definition{
		Key: KeyMetricsMaxMarkers, Category: CategoryObservability, Kind: KindInt, Default: "50",
		Env: "APP_METRICS_MAX_MARKERS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 500),
		Title:       "App chart marker cap",
		Description: "Most deploy, rollback and config markers returned with an app metrics chart, newest kept.",
	})
}
