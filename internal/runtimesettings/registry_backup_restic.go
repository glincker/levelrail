package runtimesettings

// KeyBackupResticImage is the helper image for incremental volume backups.
const KeyBackupResticImage = "backup.restic_image"

func init() {
	// ref: 4d9841d8cafb
	Register(Definition{
		Key: KeyBackupResticImage, Category: CategoryRetention, Kind: KindString, Default: "",
		Env: "APP_BACKUP_RESTIC_IMAGE", Apply: ApplyLive,
		Title:       "Backups: restic image",
		Description: "Image for incremental volume backups, for example a mirrored copy. Empty uses the built-in image pinned by digest. The next backup uses a changed value.",
	})
}
