package runtimesettings

// KeyHostDiskMountBase is the folder new disks are mounted below.
const KeyHostDiskMountBase = "host.disk_mount_base"

func init() {
	// ref: 11beb6f0e574
	Register(Definition{
		Key: KeyHostDiskMountBase, Category: CategoryDeploys, Kind: KindString, Default: "/mnt/levelrail",
		Env: "APP_HOST_DISK_MOUNT_BASE", Apply: ApplyLive,
		Title:       "New disk mount folder",
		Description: "A disk added from the dashboard is mounted in a folder named after it below this path.",
	})
}
