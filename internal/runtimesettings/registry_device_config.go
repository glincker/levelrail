package runtimesettings

import (
	"strconv"
	"time"
)

// Router and switch configuration export tunables.
const (
	KeyDeviceConfigTimeout  = "device_config.fetch_timeout"
	KeyDeviceConfigMaxBytes = "device_config.max_bytes"
)

func init() {
	// ref: 732331b7933f
	Register(Definition{
		Key: KeyDeviceConfigTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "1m", Env: "APP_DEVICE_CONFIG_FETCH_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Second, 10*time.Minute), Title: "Device config export timeout",
		Description: "How long one router or switch configuration export may take, from 1s to 10m.",
	})
	registerLimit(Definition{
		Key: KeyDeviceConfigMaxBytes, Category: CategoryDeploys, Default: strconv.Itoa(4 << 20), Env: "APP_DEVICE_CONFIG_MAX_BYTES", Apply: ApplyLive,
		Title:       "Device config size limit",
		Description: "Largest router or switch configuration that is stored. Between 64 KiB and 32 MiB.",
	}, 64<<10, 32<<20)
}
