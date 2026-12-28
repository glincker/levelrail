package runtimesettings

// KeyTransferWarnPercent raises the allowance warning.
const KeyTransferWarnPercent = "transfer.warn_percent"

func init() {
	registerHostPressureInt(KeyTransferWarnPercent, "APP_TRANSFER_WARN_PERCENT", "80", "Transfer allowance warning",
		"Warn when a server has used this percent of its monthly transfer allowance. A forecast above the allowance always warns. 0 warns on the forecast only.", 0, 100)
}
