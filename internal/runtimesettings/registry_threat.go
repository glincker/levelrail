package runtimesettings

import "time"

// Hijacked process detection keys.
const (
	KeyThreatEnabled    = "threat.enabled"
	KeyThreatCPUPercent = "threat.cpu_percent"
	KeyThreatMinRuntime = "threat.min_runtime"
	KeyThreatMinerNames = "threat.miner_names"
	KeyThreatPoolPorts  = "threat.pool_ports"
)

func init() {
	// ref: 5a80b199bdf6
	add := func(d Definition) {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyThreatEnabled, Kind: KindBool, Default: "true", Env: "APP_THREAT_ENABLED",
		Title: "Look for hijacked processes", Description: "Checks host processes for crypto miner signs when the security view or the attention feed is read. Nothing is stopped by itself."})
	add(Definition{Key: KeyThreatCPUPercent, Kind: KindInt, Default: "80", Env: "APP_THREAT_CPU_PERCENT", CheckValue: intRangeCheck(1, 100000),
		Title: "Sustained CPU sign", Description: "A process averaging at least this percent of one core over its whole life counts as busy."})
	add(Definition{Key: KeyThreatMinRuntime, Kind: KindDuration, Default: "10m", Env: "APP_THREAT_MIN_RUNTIME", CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title: "Minimum process age", Description: "Younger processes are not judged on CPU, so builds and start-up work are not flagged."})
	add(Definition{Key: KeyThreatMinerNames, Kind: KindString, Default: "xmrig,xmr-stak,minerd,cpuminer,ccminer,ethminer,nbminer,t-rex,lolminer,kdevtmpfsi,kinsing", Env: "APP_THREAT_MINER_NAMES",
		Title: "Known miner names", Description: "Comma separated process or file names that are always flagged."})
	add(Definition{Key: KeyThreatPoolPorts, Kind: KindString, Default: "3333,4444,5555,7777,14433,14444,45700", Env: "APP_THREAT_POOL_PORTS",
		Title: "Mining pool ports", Description: "Comma separated remote ports that, with sustained CPU, mark a process."})
}
