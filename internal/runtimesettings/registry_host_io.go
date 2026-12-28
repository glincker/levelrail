package runtimesettings

// Disk and network interface warning thresholds. 0 ignores a signal.
const (
	KeyHostIODiskBusyWarn    = "host.io_disk_busy_warn_percent"
	KeyHostIODiskLatencyWarn = "host.io_disk_latency_warn_ms"
	KeyHostIOMinLinkMbps     = "host.io_min_link_mbps"
	KeyHostIONetErrorsWarn   = "host.io_net_errors_warn_per_sec"
)

func init() {
	// ref: 9e6af2fd8ffd
	registerHostPressureInt(KeyHostIODiskBusyWarn, "APP_HOST_IO_DISK_BUSY_WARN_PERCENT", "90", "Disk busy warning",
		"Warn when the busiest disk averaged over the last 15 minutes was busy at least this percent of the time. 0 ignores the signal.", 0, 100)
	registerHostPressureInt(KeyHostIODiskLatencyWarn, "APP_HOST_IO_DISK_LATENCY_WARN_MS", "100", "Disk latency warning",
		"Warn when the slowest disk averaged over the last 15 minutes took at least this many ms per request. 0 ignores the signal.", 0, 60000)
	registerHostPressureInt(KeyHostIOMinLinkMbps, "APP_HOST_IO_MIN_LINK_MBPS", "1000", "Slowest expected link",
		"Warn when a connected network interface negotiated less than this many Mbit/s. 0 ignores the signal.", 0, 1000000)
	registerHostPressureInt(KeyHostIONetErrorsWarn, "APP_HOST_IO_NET_ERRORS_WARN_PER_SEC", "1", "Interface error warning",
		"Warn when errors or drops per second averaged over the last 15 minutes reach this number. 0 ignores the signal.", 0, 1000000)
}
