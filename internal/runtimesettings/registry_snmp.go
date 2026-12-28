package runtimesettings

// SNMP warning thresholds. 0 ignores a signal.
const (
	KeySNMPSupplyWarnPercent = "snmp.supply_warn_percent"
	KeySNMPTempWarnCelsius   = "snmp.temp_warn_celsius"
)

func init() {
	registerHostPressureInt(KeySNMPSupplyWarnPercent, "APP_SNMP_SUPPLY_WARN_PERCENT", "10", "Printer supply warning",
		"Mark a printer supply when it is at or below this percent. 0 ignores the signal.", 0, 100)
	registerHostPressureInt(KeySNMPTempWarnCelsius, "APP_SNMP_TEMP_WARN_CELSIUS", "60", "Network gear temperature warning",
		"Mark a device sensor at or above this many degrees Celsius. 0 ignores the signal.", 0, 150)
}
