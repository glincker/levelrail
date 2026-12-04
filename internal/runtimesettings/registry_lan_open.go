package runtimesettings

import (
	"fmt"
	"time"
)

// Settings for opening apps on hosts where no subnet limit can be enforced.
const (
	KeyLANOpenAllowUnrestricted       = "networking.lan_open_allow_unrestricted"
	KeyLANOpenUnrestrictedMaxDuration = "networking.lan_open_unrestricted_max_duration"
)

// LANOpenUnrestrictedMax is the built-in longest unrestricted opening.
const LANOpenUnrestrictedMax = time.Hour

func init() {
	// ref: e59778edf3d8
	Register(Definition{
		Key: KeyLANOpenAllowUnrestricted, Category: CategoryNetworking, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Open on my network without a subnet limit",
		Description: "Only for hosts that cannot enforce a subnet limit, such as macOS. When on, an app can be opened on the private network address after an extra confirmation, and anyone on that network can reach it over plain HTTP. Do not use it on public Wi-Fi. Never applies on Linux. Turning it off closes such openings.",
	})
	Register(Definition{
		Key: KeyLANOpenUnrestrictedMaxDuration, Category: CategoryNetworking, Kind: KindDuration, Default: LANOpenUnrestrictedMax.String(), Apply: ApplyLive,
		Title:       "Open on my network: maximum duration without a subnet limit",
		Description: "Longest an opening without a subnet limit may be requested for.",
		CheckValue: func(canonical string) error {
			if v, err := time.ParseDuration(canonical); err != nil || v < time.Minute || v > 24*time.Hour {
				return fmt.Errorf("value must be between %s and %s", time.Minute, 24*time.Hour)
			}
			return nil
		},
	})
}
