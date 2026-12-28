package runtimesettings

import "time"

// KeyMacProbeTimeout bounds the Mac server readiness probes.
const KeyMacProbeTimeout = "macos.probe_timeout"

func init() {
	Register(Definition{Key: KeyMacProbeTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "10s", Apply: ApplyLive,
		Env: "APP_MACOS_PROBE_TIMEOUT", CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title: "Mac readiness timeout", Description: "How long reading the Mac power and login settings may take."})
}
