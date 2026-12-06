package runtimesettings

// Keys for protecting rollback images from cleanups run outside the control plane.
const (
	KeyImagesRollbackHolders    = "images.rollback_holders"
	KeyImagesIntegrityInterval  = "images.integrity_interval"
	KeyImagesOutsideCleanupScan = "images.outside_cleanup_scan"
)

func init() {
	// ref: ced65f6f275d
	Register(Definition{
		Key: KeyImagesRollbackHolders, Category: CategoryDeploys, Kind: KindBool, Default: "true", Env: "APP_IMAGES_ROLLBACK_HOLDERS", Apply: ApplyLive,
		Title:       "Protect rollback images",
		Description: "Keeps one never started container per rollback pin on this server, so an image prune cannot remove the image. It does not survive a full system prune, which removes stopped containers first. Off removes the containers. A change applies within a minute.",
	})
	Register(Definition{
		Key: KeyImagesIntegrityInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "1h", Env: "APP_IMAGES_INTEGRITY_INTERVAL", Apply: ApplyLive,
		Title:       "Image integrity check interval",
		Description: "How often serving images and rollback pins are checked, lost pin tags are restored and a loss is reported. 0 turns the check off.",
	})
	Register(Definition{
		Key: KeyImagesOutsideCleanupScan, Category: CategoryDeploys, Kind: KindBool, Default: "true", Env: "APP_IMAGES_OUTSIDE_CLEANUP_SCAN", Apply: ApplyLive,
		Title:       "Look for scheduled prune commands",
		Description: "Lets the system checks read the host's cron files and systemd timers, read only and from fixed paths, for docker prune commands that can remove rollback images. Only the file path and the docker command are reported, to platform admins. Linux hosts only.",
	})
}
