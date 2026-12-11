package runtimesettings

// Limits on what other instances may store here. Env vars only seed the defaults.
const (
	KeyBackupPeerQuotaMiB = "backup.peer_quota_mib"
	KeyBackupPeerMaxPuts  = "backup.peer_max_concurrent_uploads"
)

func init() {
	// ref: 6d5962339eda
	registerLimit(Definition{
		Key: KeyBackupPeerQuotaMiB, Category: CategoryDeploys, Default: "102400", Env: "APP_PEER_QUOTA_MIB", Apply: ApplyLive,
		Title:       "Peer backup space per server",
		Description: "Most disk space, in MiB, that each other server may use for its backups here. A change applies to the next upload.",
	}, 1, 1<<30)
	registerLimit(Definition{
		Key: KeyBackupPeerMaxPuts, Category: CategoryDeploys, Default: "4", Env: "APP_PEER_MAX_CONCURRENT_UPLOADS", Apply: ApplyLive,
		Title:       "Peer backup parallel uploads",
		Description: "Most uploads one other server may run here at the same time. Between 1 and 64.",
	}, 1, 64)
}
