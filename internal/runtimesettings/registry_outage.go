package runtimesettings

import "time"

// Outage record keys.
const (
	KeyOutageProbeTargets = "outage.probe_targets"
	KeyOutageInterval     = "outage.interval"
	KeyOutageMinGap       = "outage.min_gap"
)

func init() {
	// ref: 92e6d91fd07e
	add := func(d Definition) {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyOutageProbeTargets, Kind: KindString, Default: "", Env: "APP_OUTAGE_PROBE_TARGETS",
		Title: "Uplink test addresses", Description: "Comma separated host:port addresses, for example 1.1.1.1:443. The uplink is down when none answers. Empty turns the uplink watch off."})
	add(Definition{Key: KeyOutageInterval, Kind: KindDuration, Default: "1m", Env: "APP_OUTAGE_INTERVAL", CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title: "Outage check interval", Description: "How often the heartbeat is written and the uplink tested."})
	add(Definition{Key: KeyOutageMinGap, Kind: KindDuration, Default: "3m", Env: "APP_OUTAGE_MIN_GAP", CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title: "Shortest outage recorded", Description: "Shorter gaps, such as a quick restart, are not recorded."})
}
