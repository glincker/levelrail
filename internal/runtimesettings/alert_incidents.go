package runtimesettings

// Settings for opening internal incidents from critical alerts.
const (
	KeyAlertIncidentsEnabled = "incidents.from_critical_alerts"
	KeyAlertIncidentsPerHour = "incidents.alert_max_per_hour"
)

func init() {
	// ref: cdcbd24dd723
	Register(Definition{
		Key: KeyAlertIncidentsEnabled, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_INCIDENTS_FROM_CRITICAL_ALERTS", Apply: ApplyLive,
		Title:       "Incidents from critical alerts",
		Description: "Open one internal incident for each critical alert rule that is firing, and resolve it when the alert resolves. Nothing is published without a person.",
	})
	Register(Definition{
		Key: KeyAlertIncidentsPerHour, Category: CategoryObservability, Kind: KindInt, Default: "10",
		Env: "APP_INCIDENTS_ALERT_MAX_PER_HOUR", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "New alert incidents per hour",
		Description: "Most incidents that critical alerts may open in one hour, from 1 to 1000.",
	})
}
