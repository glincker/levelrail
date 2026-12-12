package runtimesettings

import (
	"errors"
	"strings"
	"time"
)

// UPS (NUT server) setting keys. The password lives in secret storage, not here.
const (
	KeyUPSEnabled         = "ups.enabled"
	KeyUPSHost            = "ups.host"
	KeyUPSPort            = "ups.port"
	KeyUPSName            = "ups.name"
	KeyUPSUsername        = "ups.username"
	KeyUPSPollInterval    = "ups.poll_interval"
	KeyUPSShutdownEnabled = "ups.shutdown_enabled"
	KeyUPSShutdownCharge  = "ups.shutdown_charge_percent"
	KeyUPSShutdownRuntime = "ups.shutdown_runtime"
	KeyUPSConfirmReadings = "ups.confirm_readings"
	KeyUPSRestoreDelay    = "ups.restore_delay"
	KeyUPSStageWait       = "ups.stage_wait"
	KeyUPSNodes           = "ups.nodes"
)

func init() {
	// ref: e10e55dc1852
	add := func(d Definition) {
		d.Category, d.Apply = CategoryDeploys, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyUPSEnabled, Kind: KindBool, Default: "false", Env: "APP_UPS_ENABLED",
		Title: "Read a UPS", Description: "Read battery state from a NUT server."})
	add(Definition{Key: KeyUPSHost, Kind: KindString, Default: "", Env: "APP_UPS_HOST", CheckValue: upsWordCheck,
		Title: "NUT server host", Description: "Host name or IP of the NUT server (upsd)."})
	add(Definition{Key: KeyUPSPort, Kind: KindInt, Default: "3493", Env: "APP_UPS_PORT", CheckValue: intRangeCheck(1, 65535),
		Title: "NUT server port", Description: "TCP port of upsd."})
	add(Definition{Key: KeyUPSName, Kind: KindString, Default: "ups", Env: "APP_UPS_NAME", CheckValue: upsWordCheck,
		Title: "UPS name", Description: "Name of the UPS in the NUT server's ups.conf."})
	add(Definition{Key: KeyUPSUsername, Kind: KindString, Default: "", Env: "APP_UPS_USERNAME", CheckValue: upsWordCheck,
		Title: "NUT user", Description: "Only needed when upsd asks for a login."})
	add(Definition{Key: KeyUPSPollInterval, Kind: KindDuration, Default: "10s", Env: "APP_UPS_POLL_INTERVAL", CheckValue: durationRangeCheck(2*time.Second, 5*time.Minute),
		Title: "UPS poll interval", Description: "How often the UPS is read, from 2s to 5m."})
	add(Definition{Key: KeyUPSShutdownEnabled, Kind: KindBool, Default: "false", Env: "APP_UPS_SHUTDOWN_ENABLED",
		Title: "Ordered stop on low battery", Description: "Stop apps, then databases, when the battery runs low, and start them again when power returns."})
	add(Definition{Key: KeyUPSShutdownCharge, Kind: KindInt, Default: "30", Env: "APP_UPS_SHUTDOWN_CHARGE_PERCENT", CheckValue: intRangeCheck(0, 95),
		Title: "Stop at battery percent", Description: "Stop when the charge on battery is at or below this; 0 ignores charge. The UPS low battery flag always counts."})
	add(Definition{Key: KeyUPSShutdownRuntime, Kind: KindDuration, Default: "5m", Env: "APP_UPS_SHUTDOWN_RUNTIME", CheckValue: durationRangeCheck(0, 4*time.Hour),
		Title: "Stop at remaining runtime", Description: "Stop when the estimated runtime on battery is at or below this; 0s ignores runtime."})
	add(Definition{Key: KeyUPSConfirmReadings, Kind: KindInt, Default: "2", Env: "APP_UPS_CONFIRM_READINGS", CheckValue: intRangeCheck(1, 20),
		Title: "Low readings before stopping", Description: "Consecutive low readings needed before anything is stopped."})
	add(Definition{Key: KeyUPSRestoreDelay, Kind: KindDuration, Default: "2m", Env: "APP_UPS_RESTORE_DELAY", CheckValue: durationRangeCheck(0, time.Hour),
		Title: "Power stable before restart", Description: "How long line power has to hold before stopped resources start again."})
	add(Definition{Key: KeyUPSStageWait, Kind: KindDuration, Default: "30s", Env: "APP_UPS_STAGE_WAIT", CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title: "Wait between stages", Description: "Longest wait for one stage to stop or start before the next one."})
	add(Definition{Key: KeyUPSNodes, Kind: KindStringList, Default: "", Env: "APP_UPS_NODES",
		Title: "Other nodes on this UPS", Description: "Node IDs powered by the same UPS. The control plane host is always included."})
}

func upsWordCheck(v string) error {
	if strings.ContainsAny(v, " \t\r\n\"\\") {
		return errors.New("must not contain spaces, quotes or backslashes")
	}
	return nil
}
