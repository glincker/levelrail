package runtimesettings

// KeyMonitorsEnabled turns the uptime monitor engine on or off without a restart.
const KeyMonitorsEnabled = "monitors.enabled"

func init() {
	Register(Definition{
		Key: KeyMonitorsEnabled, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_MONITORS_ENABLED", Apply: ApplyLive,
		Title:       "Uptime monitors",
		Description: "Run uptime monitors (http, tcp, tls, dns, ping and cron heartbeat checks). Turning it on starts the engine and turning it off stops it within seconds; saved monitors and history are kept.",
	})
}

// KeyMonitorUnknownRounds is how many unjudged rounds in a row raise the unknown monitor alert.
const KeyMonitorUnknownRounds = "monitors.unknown_alert_rounds"

func init() {
	Register(Definition{
		Key: KeyMonitorUnknownRounds, Category: CategoryObservability, Kind: KindInt, Default: "5",
		Env: "APP_MONITOR_UNKNOWN_ALERT_ROUNDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10000),
		Title:       "Unknown monitor alert after",
		Description: "Check rounds in a row without enough location answers before the monitor_unknown alert fires, from 1 to 10000. 0 turns it off.",
	})
}

// KeyMonitorsAutoWatch adds a monitor for every domain first seen while it is on.
const KeyMonitorsAutoWatch = "monitors.auto_watch"

func init() {
	Register(Definition{
		Key: KeyMonitorsAutoWatch, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_MONITORS_AUTO_WATCH", Apply: ApplyLive,
		Title:       "Watch new domains",
		Description: "Add an HTTPS uptime monitor for each app domain added after this is turned on, once it is serving. Wildcard, non-public and password protected domains are skipped, a deleted monitor is not recreated, and it stops at the monitor limit. Needs uptime monitors.",
	})
}
