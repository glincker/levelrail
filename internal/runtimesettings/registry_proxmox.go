package runtimesettings

import "time"

// Proxmox keys. The connection and its token live in secret storage, not here.
const (
	KeyProxmoxTimeout     = "proxmox.timeout"
	KeyProxmoxGuestLookup = "proxmox.address_lookups"
	KeyProxmoxStaleAfter  = "proxmox.backup_stale_after"
	KeyProxmoxTaskLimit   = "proxmox.backup_task_limit"
)

func init() {
	// ref: 5f698976f169
	Register(Definition{Key: KeyProxmoxTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "10s", Apply: ApplyLive,
		Env: "APP_PROXMOX_TIMEOUT", CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title: "Proxmox request timeout", Description: "How long one Proxmox API request may take, from 1s to 1m."})
	Register(Definition{Key: KeyProxmoxGuestLookup, Category: CategoryNetworking, Kind: KindInt, Default: "20", Apply: ApplyLive,
		Env: "APP_PROXMOX_ADDRESS_LOOKUPS", CheckValue: intRangeCheck(0, 500),
		Title: "Proxmox address lookups", Description: "Most running guests asked for their address to match them to servers; 0 matches by name only."})
	Register(Definition{Key: KeyProxmoxStaleAfter, Category: CategoryNetworking, Kind: KindDuration, Default: "48h", Apply: ApplyLive,
		Env: "APP_PROXMOX_BACKUP_STALE_AFTER", CheckValue: durationRangeCheck(time.Hour, 90*24*time.Hour),
		Title: "Proxmox backup is stale after", Description: "A guest whose newest backup is older than this is marked stale."})
	Register(Definition{Key: KeyProxmoxTaskLimit, Category: CategoryNetworking, Kind: KindInt, Default: "100", Apply: ApplyLive,
		Env: "APP_PROXMOX_BACKUP_TASK_LIMIT", CheckValue: intRangeCheck(10, 500),
		Title: "Proxmox backup tasks read", Description: "Recent backup tasks read per node to find failures."})
}
