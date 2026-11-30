package runtimesettings

// Standing backup policy: protect new databases and volumes on create.
const (
	KeyBackupAutoProtect       = "backup.auto_protect"
	KeyBackupAutoProtectTarget = "backup.auto_protect_target"
)

func init() {
	Register(Definition{
		Key: KeyBackupAutoProtect, Category: CategoryRetention, Kind: KindBool, Default: "false",
		Env: "APP_BACKUP_AUTO_PROTECT", Apply: ApplyLive,
		Title:       "Backups: protect new databases and volumes",
		Description: "When on and a target is chosen, a database or app volume created afterwards gets a backup schedule on that target with the default schedule and retention. Nothing existing is changed and nothing is ever deleted. Needs backup.auto_protect_target.",
	})
	Register(Definition{
		Key: KeyBackupAutoProtectTarget, Category: CategoryRetention, Kind: KindString, Default: "",
		Env: "APP_BACKUP_AUTO_PROTECT_TARGET", Apply: ApplyLive,
		Title:       "Backups: target for new resources",
		Description: "ID of an existing backup target used by backup.auto_protect. Empty means the policy does nothing. The next created resource uses a changed value.",
	})
}
