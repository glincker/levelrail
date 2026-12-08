package runtimesettings

// KeyHardwareTempWarnCelsius is the sensor temperature the doctor warns at.
const KeyHardwareTempWarnCelsius = "observability.hardware_temp_warn_celsius" // #nosec G101 -- setting name, not a secret

func init() {
	// ref: 6e6458393ba1
	Register(Definition{
		Key: KeyHardwareTempWarnCelsius, Category: CategoryObservability, Kind: KindInt, Default: "85",
		Env: "APP_DOCTOR_TEMP_WARN_CELSIUS", Apply: ApplyLive, CheckValue: intRangeCheck(40, 120),
		Title:       "Hardware temperature warning",
		Description: "The hardware health check warns when any sensor on the control plane host reaches this many degrees Celsius, from 40 to 120.",
	})
}
