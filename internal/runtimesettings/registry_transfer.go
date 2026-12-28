package runtimesettings

// KeyTransferWarnPercent raises the allowance warning.
const KeyTransferWarnPercent = "transfer.warn_percent"

// KeyTransferHistoryDays bounds the stored daily byte counts.
const KeyTransferHistoryDays = "transfer.history_days"

func init() {
	// ref: 99360c6a487b
	registerHostPressureInt(KeyTransferWarnPercent, "APP_TRANSFER_WARN_PERCENT", "80", "Transfer allowance warning",
		"Warn when a server has used this percent of its monthly transfer allowance. A forecast above the allowance always warns. 0 warns on the forecast only.", 0, 100)
	registerHostPressureInt(KeyTransferHistoryDays, "APP_TRANSFER_HISTORY_DAYS", "400", "Transfer history days",
		"How many days of daily transfer counts are kept. At least 62, so the current billing period stays whole.", 62, 3650)
}
