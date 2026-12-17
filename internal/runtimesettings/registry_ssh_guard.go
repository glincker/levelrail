package runtimesettings

import "time"

// SSH guard setting keys. Node lists are written by the SSH guard API.
const (
	KeySSHGuardNodes         = "ssh_guard.nodes"
	KeySSHGuardAllow         = "ssh_guard.allow"
	KeySSHGuardMaxFailures   = "ssh_guard.max_failures"
	KeySSHGuardWindow        = "ssh_guard.window"
	KeySSHGuardBlockDuration = "ssh_guard.block_duration"
	KeySSHGuardMaxBlocks     = "ssh_guard.max_blocks"
	KeySSHGuardInterval      = "ssh_guard.check_interval"
)

func init() {
	// ref: b9521d118dac
	add := func(d Definition) {
		d.Category, d.Apply = CategorySecurity, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeySSHGuardNodes, Kind: KindStringList, Default: "",
		Title: "Nodes with SSH guard", Description: "Node IDs where repeated SSH login failures block the source. Empty means off."})
	add(Definition{Key: KeySSHGuardAllow, Kind: KindStringList, Default: "",
		Title: "SSH guard allowlist", Description: "Entries of the form node=address or node=CIDR that are never blocked."})
	add(Definition{Key: KeySSHGuardMaxFailures, Kind: KindInt, Default: "5", CheckValue: intRangeCheck(2, 1000),
		Title: "Failures before a block", Description: "SSH login failures from one address inside the window."})
	add(Definition{Key: KeySSHGuardWindow, Kind: KindDuration, Default: "10m", CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title: "Failure window", Description: "How far back failures are counted."})
	add(Definition{Key: KeySSHGuardBlockDuration, Kind: KindDuration, Default: "1h", CheckValue: durationRangeCheck(time.Minute, 7*24*time.Hour),
		Title: "Block duration", Description: "How long a source stays blocked."})
	add(Definition{Key: KeySSHGuardMaxBlocks, Kind: KindInt, Default: "256", CheckValue: intRangeCheck(1, 10000),
		Title: "Most active blocks per node", Description: "No new block is added past this number."})
	add(Definition{Key: KeySSHGuardInterval, Kind: KindDuration, Default: "30s", CheckValue: durationRangeCheck(5*time.Second, 10*time.Minute),
		Title: "Check interval", Description: "How often the SSH log is read on each guarded node."})
}
