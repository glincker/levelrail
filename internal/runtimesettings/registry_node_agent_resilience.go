package runtimesettings

import (
	"time"

	"github.com/glincker/levelrail/internal/updatewindow"
)

// Agent offline buffer and self-update health limits.
const (
	KeyAgentBufferMaxItems     = "nodes.agent_buffer_max_items"
	KeyAgentBufferMaxBytes     = "nodes.agent_buffer_max_bytes"
	KeyAgentUpdateHealthFailed = "nodes.agent_update_health_failures"
	KeyAgentAutoUpdate         = "nodes.agent_auto_update"
	KeyAgentUpdateWindow       = "nodes.agent_update_window"
	KeyAgentUpdateChannel      = "nodes.agent_update_channel"
	KeyAgentUpdateHeldNodes    = "nodes.agent_update_held_nodes"
	KeyAgentUpdateForceNodes   = "nodes.agent_update_force_nodes"
	KeyAgentUpdateWaveSize     = "nodes.agent_update_wave_size"
	KeyAgentUpdateWavePercent  = "nodes.agent_update_wave_percent"
	KeyAgentUpdateWaveCount    = "nodes.agent_update_wave_count"
	KeyAgentUpdateWaveSoak     = "nodes.agent_update_wave_soak_seconds"
	KeyAgentUpdateRollout      = "nodes.agent_update_rollout"
	KeyNodeDrainStallSeconds   = "nodes.drain_stall_seconds"
	KeyAgentFenceRequired      = "agent.fence_required"
	KeyAgentReadTimeout        = "nodes.agent_read_timeout"
	KeyAgentCallTimeout        = "nodes.agent_call_timeout"
	KeyAgentSlowRetry          = "nodes.agent_slow_retry"
	KeyAgentSlowTripAfter      = "nodes.agent_slow_trip_after"
	KeyStaleRouteMaxAge        = "nodes.stale_route_max_age"
	agentBufferItemsCeiling    = 100000
	agentBufferBytesCeiling    = 256 << 20
	agentUpdateFailuresCeiling = 20
	agentUpdateWaveCeiling     = 100
	agentUpdateWaveCountMax    = 20
	agentUpdateWaveSoakMax     = 86400
)

func windowCheck(v string) error {
	_, err := updatewindow.Parse(v)
	return err
}

func init() {
	Register(Definition{
		Key: KeyAgentBufferMaxItems, Category: CategoryObservability, Kind: KindInt, Default: "2000",
		Env: "APP_NODE_AGENT_BUFFER_MAX_ITEMS", Apply: ApplyLive, CheckValue: intRangeCheck(0, agentBufferItemsCeiling),
		Title:       "Agent offline buffer samples",
		Description: "Most metric and event samples an agent keeps while the control plane is unreachable, replayed oldest first on reconnect. 0 turns buffering off.",
	})
	Register(Definition{
		Key: KeyAgentBufferMaxBytes, Category: CategoryObservability, Kind: KindInt, Default: "4194304",
		Env: "APP_NODE_AGENT_BUFFER_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(0, agentBufferBytesCeiling),
		Title:       "Agent offline buffer bytes",
		Description: "Most bytes an agent holds in its offline buffer. The oldest samples are dropped first. 0 turns buffering off.",
	})
	Register(Definition{
		Key: KeyAgentUpdateHealthFailed, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_NODE_AGENT_UPDATE_HEALTH_FAILURES", Apply: ApplyLive, CheckValue: intRangeCheck(1, agentUpdateFailuresCeiling),
		Title:       "Agent update rollback after failures",
		Description: "Consecutive failed health checks after an agent update before the update check tells the agent to return to its last good version, from 1 to 20.",
	})
	Register(Definition{
		Key: KeyAgentAutoUpdate, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_NODE_AGENT_AUTO_UPDATE", Apply: ApplyLive,
		Title:       "Agent automatic update",
		Description: "When on, agents that check for updates install the control plane version and restart themselves. Off by default: agents then only update when an operator runs levelrail-agent self-update --apply.",
	})
	Register(Definition{
		Key: KeyAgentUpdateWindow, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "APP_NODE_AGENT_UPDATE_WINDOW", Apply: ApplyLive, CheckValue: windowCheck,
		Title:       "Agent update window",
		Description: "Daily HH:MM-HH:MM range, in the control plane's local time, when automatic agent updates may install, for example 02:00-05:00. Empty means any time. An operator can still update anyway.",
	})
	Register(Definition{
		Key: KeyAgentUpdateChannel, Category: CategoryObservability, Kind: KindString, Default: "stable",
		Env: "APP_NODE_AGENT_UPDATE_CHANNEL", Apply: ApplyLive, AllowedStrings: []string{"stable", "hold-minor"},
		Title:       "Agent update channel",
		Description: "stable lets agents follow the control plane version automatically. hold-minor only installs patch updates automatically; minor and major updates wait for an explicit apply.",
	})
	Register(Definition{
		Key: KeyAgentUpdateHeldNodes, Category: CategoryObservability, Kind: KindStringList, Default: "",
		Env: "APP_NODE_AGENT_UPDATE_HELD_NODES", Apply: ApplyLive,
		Title:       "Agent update held nodes",
		Description: "Node ids whose agents never update automatically. Managed with the CLI command nodes agent-update hold and unhold. An operator can still update anyway.",
	})
	Register(Definition{
		Key: KeyAgentUpdateForceNodes, Category: CategoryObservability, Kind: KindStringList, Default: "",
		Env: "APP_NODE_AGENT_UPDATE_FORCE_NODES", Apply: ApplyLive,
		Title:       "Agent update anyway queue",
		Description: "Node ids with a one-time Update anyway request. Each entry is cleared when that agent picks it up; it never turns on automatic updates.",
	})
	Register(Definition{
		Key: KeyAgentUpdateWaveSize, Category: CategoryObservability, Kind: KindInt, Default: "0",
		Env: "APP_NODE_AGENT_UPDATE_WAVE_SIZE", Apply: ApplyLive, CheckValue: intRangeCheck(0, agentUpdateWaveCeiling),
		Title:       "Agent update wave size",
		Description: "How many nodes update first, in node id order. The rest wait until the wave runs the new version and is online, and the rollout halts if a wave node rolls back. 0 updates every node as soon as it is allowed.",
	})
	Register(Definition{
		Key: KeyAgentUpdateWavePercent, Category: CategoryObservability, Kind: KindInt, Default: "0",
		Env: "APP_NODE_AGENT_UPDATE_WAVE_PERCENT", Apply: ApplyLive, CheckValue: intRangeCheck(0, agentUpdateWaveCeiling),
		Title:       "Agent update wave percent",
		Description: "Wave size as a percent of the fleet, rounded up. When both this and the wave size are set the larger wave wins. 0 uses only the wave size.",
	})
	Register(Definition{
		Key: KeyAgentUpdateWaveCount, Category: CategoryObservability, Kind: KindInt, Default: "2",
		Env: "APP_NODE_AGENT_UPDATE_WAVE_COUNT", Apply: ApplyLive, CheckValue: intRangeCheck(2, agentUpdateWaveCountMax),
		Title:       "Agent update wave count",
		Description: "How many waves a staged rollout uses, from 2 to 20. Each wave waits for the one before it to run the new version, stay online and finish the health window. The last wave takes every remaining node.",
	})
	Register(Definition{
		Key: KeyAgentUpdateWaveSoak, Category: CategoryObservability, Kind: KindInt, Default: "0",
		Env: "APP_NODE_AGENT_UPDATE_WAVE_SOAK_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, agentUpdateWaveSoakMax),
		Title:       "Agent update wave health window",
		Description: "Seconds a wave must run the new version before the next wave may start, from 0 to 86400. 0 moves on as soon as the wave is online on the new version.",
	})
	Register(Definition{
		Key: KeyAgentUpdateRollout, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "APP_NODE_AGENT_UPDATE_ROLLOUT", Apply: ApplyLive,
		Title:       "Agent update rollout control",
		Description: "Saved pause, abort or resume of the current staged agent rollout. Managed with the CLI command nodes agent-update rollout; do not edit by hand.",
	})
	Register(Definition{
		Key: KeyAgentFenceRequired, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_AGENT_FENCE_REQUIRED", Apply: ApplyLive,
		Title:       "Require fence tokens on agents",
		Description: "When on, stop, remove and cleanup requests are refused for nodes whose agent does not understand fence tokens, so a paused node can never replay a stale action. Off keeps mixed-version fleets working; turn it on once every agent is updated.",
	})
	Register(Definition{
		Key: KeyNodeDrainStallSeconds, Category: CategoryObservability, Kind: KindInt, Default: "600",
		Env: "APP_NODE_DRAIN_STALL_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(30, 86400),
		Title:       "Node drain stall seconds",
		Description: "Seconds a running node drain may go without progress before it is shown as stalled, from 30 to 86400.",
	})
	Register(Definition{
		Key: KeyAgentReadTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "20s",
		Env: "APP_AGENT_READ_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:       "Node lookup timeout",
		Description: "How long one container lookup on a remote node may take, from 1s to 10m. A node that misses it several times in a row is marked slow, so its apps wait without holding up other nodes.",
	})
	Register(Definition{
		Key: KeyAgentCallTimeout, Category: CategoryObservability, Kind: KindDuration, Default: "15m",
		Env: "APP_AGENT_CALL_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Node call timeout",
		Description: "Longest wait for any other call to a remote node that has no deadline of its own, from 1m to 24h.",
	})
	Register(Definition{
		Key: KeyAgentSlowRetry, Category: CategoryObservability, Kind: KindDuration, Default: "30s",
		Env: "APP_AGENT_SLOW_RETRY", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Slow node retry interval",
		Description: "While a node is marked slow, how often one lookup is let through to check whether it answers again, from 1s to 1h. Other lookups fail at once until it does.",
	})
	Register(Definition{
		Key: KeyAgentSlowTripAfter, Category: CategoryObservability, Kind: KindInt, Default: "3",
		Env: "APP_AGENT_SLOW_TRIP_AFTER", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Slow node after timeouts",
		Description: "Lookup timeouts in a row before a node is marked slow, from 1 to 100. Timeouts while an image pull or build runs on the node are not counted.",
	})
	Register(Definition{
		Key: KeyStaleRouteMaxAge, Category: CategoryObservability, Kind: KindDuration, Default: "10m",
		Env: "APP_STALE_ROUTE_MAX_AGE", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 24*time.Hour),
		Title:       "Slow node route reuse limit",
		Description: "While a remote node does not answer, how long its apps keep the last known route, from 0s to 24h. 0s turns reuse off.",
	})
}
