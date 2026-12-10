package runtimesettings

// KeyHardwareTempWarnCelsius is the sensor temperature the doctor warns at.
const KeyHardwareTempWarnCelsius = "observability.hardware_temp_warn_celsius" // #nosec G101 -- setting name, not a secret

// Disk SMART warning levels for the hardware health check.
const (
	KeyHardwareDiskTempWarnCelsius = "observability.hardware_disk_temp_warn_celsius" // #nosec G101 -- setting name, not a secret
	KeyHardwareDiskBadSectorsWarn  = "observability.hardware_disk_bad_sectors_warn"  // #nosec G101 -- setting name, not a secret
	KeyHardwareNVMeErrorsWarn      = "observability.hardware_nvme_media_errors_warn" // #nosec G101 -- setting name, not a secret
	KeyHardwareNVMeUsedWarnPercent = "observability.hardware_nvme_used_warn_percent" // #nosec G101 -- setting name, not a secret
)

func init() {
	// ref: 6e6458393ba1
	Register(Definition{
		Key: KeyHardwareTempWarnCelsius, Category: CategoryObservability, Kind: KindInt, Default: "85",
		Env: "APP_DOCTOR_TEMP_WARN_CELSIUS", Apply: ApplyLive, CheckValue: intRangeCheck(40, 120),
		Title:       "Hardware temperature warning",
		Description: "The hardware health check warns when any sensor on the control plane host reaches this many degrees Celsius, from 40 to 120.",
	})
	Register(Definition{
		Key: KeyHardwareDiskTempWarnCelsius, Category: CategoryObservability, Kind: KindInt, Default: "60",
		Env: "APP_DOCTOR_DISK_TEMP_WARN_CELSIUS", Apply: ApplyLive, CheckValue: intRangeCheck(30, 100),
		Title:       "Disk temperature warning",
		Description: "The hardware health check warns when a disk on the control plane host reaches this many degrees Celsius, from 30 to 100.",
	})
	Register(Definition{
		Key: KeyHardwareDiskBadSectorsWarn, Category: CategoryObservability, Kind: KindInt, Default: "1",
		Env: "APP_DOCTOR_DISK_BAD_SECTORS_WARN", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100000),
		Title:       "Disk bad sector warning",
		Description: "The hardware health check warns when a SATA disk reports this many reallocated or pending sectors, from 1 to 100000.",
	})
	Register(Definition{
		Key: KeyHardwareNVMeErrorsWarn, Category: CategoryObservability, Kind: KindInt, Default: "1",
		Env: "APP_DOCTOR_NVME_MEDIA_ERRORS_WARN", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100000),
		Title:       "NVMe media error warning",
		Description: "The hardware health check warns when an NVMe disk reports this many media errors, from 1 to 100000.",
	})
	Register(Definition{
		Key: KeyHardwareNVMeUsedWarnPercent, Category: CategoryObservability, Kind: KindInt, Default: "90",
		Env: "APP_DOCTOR_NVME_USED_WARN_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(50, 255),
		Title:       "NVMe wear warning",
		Description: "The hardware health check warns when an NVMe disk reports this percentage of its rated endurance as used, from 50 to 255.",
	})
}
