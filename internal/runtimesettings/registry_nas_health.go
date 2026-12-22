package runtimesettings

import "time"

// NAS health polling and default threshold keys. A host's own threshold wins over these.
const (
	KeyNASHealthPollEnabled  = "nas.health_poll_enabled"
	KeyNASHealthPollInterval = "nas.health_poll_interval"
	KeyNASHealthConfirm      = "nas.health_confirm_readings"
	KeyNASHealthHistoryKeep  = "nas.health_history_keep"
	KeyNASDiskHeatWarnC      = "nas.disk_temp_warn_c"
	KeyNASDiskHeatCritC      = "nas.disk_temp_crit_c"
	KeyNASVolumeWarnPercent  = "nas.volume_warn_percent"
	KeyNASVolumeCritPercent  = "nas.volume_crit_percent"
)

func init() {
	// ref: aef72e782277
	add := func(d Definition) {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyNASHealthPollEnabled, Kind: KindBool, Default: "true", Env: "APP_NAS_HEALTH_POLL_ENABLED",
		Title: "Watch NAS health", Description: "Poll every NAS monitored over SNMP and alert when its health changes."})
	add(Definition{Key: KeyNASHealthPollInterval, Kind: KindDuration, Default: "5m", Env: "APP_NAS_HEALTH_POLL_INTERVAL", CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title: "NAS poll interval", Description: "How often each monitored NAS is read, from 1m to 24h."})
	add(Definition{Key: KeyNASHealthConfirm, Kind: KindInt, Default: "2", Env: "APP_NAS_HEALTH_CONFIRM_READINGS", CheckValue: intRangeCheck(1, 20),
		Title: "Readings before a NAS alert", Description: "Consecutive polls that must agree on a changed state before an alert is sent."})
	add(Definition{Key: KeyNASHealthHistoryKeep, Kind: KindDuration, Default: "720h", Env: "APP_NAS_HEALTH_HISTORY_KEEP", CheckValue: durationRangeCheck(time.Hour, 2160*time.Hour),
		Title: "NAS health history", Description: "How long scheduled NAS readings are kept, from 1h to 2160h."})
	add(Definition{Key: KeyNASDiskHeatWarnC, Kind: KindInt, Default: "50", Env: "APP_NAS_DISK_TEMP_WARN_C", CheckValue: intRangeCheck(1, 120),
		Title: "NAS disk temperature warning", Description: "Default warning temperature in C for a NAS disk."})
	add(Definition{Key: KeyNASDiskHeatCritC, Kind: KindInt, Default: "60", Env: "APP_NAS_DISK_TEMP_CRIT_C", CheckValue: intRangeCheck(1, 120),
		Title: "NAS disk temperature critical", Description: "Default critical temperature in C for a NAS disk."})
	add(Definition{Key: KeyNASVolumeWarnPercent, Kind: KindInt, Default: "80", Env: "APP_NAS_VOLUME_WARN_PERCENT", CheckValue: intRangeCheck(1, 100),
		Title: "NAS volume warning", Description: "Default volume use in percent that raises a warning."})
	add(Definition{Key: KeyNASVolumeCritPercent, Kind: KindInt, Default: "90", Env: "APP_NAS_VOLUME_CRIT_PERCENT", CheckValue: intRangeCheck(1, 100),
		Title: "NAS volume critical", Description: "Default volume use in percent that is critical."})
}
