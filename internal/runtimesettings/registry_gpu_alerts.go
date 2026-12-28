package runtimesettings

// GPU warning thresholds. 0 ignores a signal.
const (
	KeyGPUVRAMWarnPercent = "gpu.vram_warn_percent"
	KeyGPUTempWarnCelsius = "gpu.temp_warn_celsius" //nolint:gosec // a settings key, not a credential
)

func init() {
	// ref: d1f828616908
	registerHostPressureInt(KeyGPUVRAMWarnPercent, "APP_GPU_VRAM_WARN_PERCENT", "95", "GPU memory warning",
		"Warn when a GPU's memory averaged over the last 15 minutes is at least this full. 0 ignores the signal.", 0, 100)
	registerHostPressureInt(KeyGPUTempWarnCelsius, "APP_GPU_TEMP_WARN_CELSIUS", "85", "GPU temperature warning",
		"Warn when the hottest GPU averaged over the last 15 minutes is at least this many degrees Celsius. 0 ignores the signal.", 0, 150)
}
