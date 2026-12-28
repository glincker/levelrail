package runtimesettings

import "time"

// SNMP warning thresholds. 0 ignores a signal.
const (
	KeySNMPSupplyWarnPercent = "snmp.supply_warn_percent"
	KeySNMPTempWarnCelsius   = "snmp.temp_warn_celsius" //nolint:gosec // a settings key, not a credential
	KeySNMPSampleInterval    = "snmp.sample_interval"
	KeySNMPHistorySamples    = "snmp.history_samples"
)

func init() {
	// ref: 40bb530baeb7
	registerHostPressureInt(KeySNMPSupplyWarnPercent, "APP_SNMP_SUPPLY_WARN_PERCENT", "10", "Printer supply warning",
		"Mark a printer supply when it is at or below this percent. 0 ignores the signal.", 0, 100)
	registerHostPressureInt(KeySNMPTempWarnCelsius, "APP_SNMP_TEMP_WARN_CELSIUS", "60", "Network gear temperature warning",
		"Mark a device sensor at or above this many degrees Celsius. 0 ignores the signal.", 0, 150)
	Register(Definition{
		Key: KeySNMPSampleInterval, Category: CategoryObservability, Kind: KindDuration, Default: "15m",
		Env: "APP_SNMP_SAMPLE_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 24*time.Hour),
		Title:       "SNMP sampling interval",
		Description: "How often SNMP devices are read for history and alerts. 0 turns sampling off.",
	})
	registerHostPressureInt(KeySNMPHistorySamples, "APP_SNMP_HISTORY_SAMPLES", "672", "SNMP history samples",
		"How many readings are kept for each SNMP device.", 1, 10000)
}
