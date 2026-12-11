package runtimesettings

// Standing backup policy: protect new databases and volumes on create.
const (
	KeyBackupAutoProtect       = "backup.auto_protect"
	KeyBackupAutoProtectTarget = "backup.auto_protect_target"
)

// Newly attached volumes, their retention, and incremental repository checks.
const (
	KeyBackupAutoProtectVolumes     = "backup.auto_protect_volumes"
	KeyBackupAutoProtectKeepDaily   = "backup.auto_protect_keep_daily"
	KeyBackupAutoProtectKeepWeekly  = "backup.auto_protect_keep_weekly" //nolint:gosec // setting key, not a credential
	KeyBackupAutoProtectKeepMonthly = "backup.auto_protect_keep_monthly"
	KeyBackupRepoCheckIntervalHours = "backup.repo_check_interval_hours"
	KeyBackupRepoCheckSubsets       = "backup.repo_check_subsets"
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
		Description: "ID of an existing backup target used by backup.auto_protect and backup.auto_protect_volumes. Empty means backup.auto_protect does nothing, and newly attached volumes use the oldest off disk target, else a local one. The next created resource uses a changed value.",
	})
	Register(Definition{
		Key: KeyBackupAutoProtectVolumes, Category: CategoryRetention, Kind: KindBool, Default: "true",
		Env: "APP_BACKUP_AUTO_PROTECT_VOLUMES", Apply: ApplyLive,
		Title:       "Backups: protect newly attached volumes",
		Description: "A volume attached from now on gets a daily backup once a backup target exists. Volumes that were already attached are not changed. Clearing a volume's schedule opts it out. Shares are not included.",
	})
	for _, k := range []struct{ key, env, def, title string }{
		{KeyBackupAutoProtectKeepDaily, "APP_BACKUP_AUTO_PROTECT_KEEP_DAILY", "7", "Backups: daily copies for new volumes"},
		{KeyBackupAutoProtectKeepWeekly, "APP_BACKUP_AUTO_PROTECT_KEEP_WEEKLY", "4", "Backups: weekly copies for new volumes"},
		{KeyBackupAutoProtectKeepMonthly, "APP_BACKUP_AUTO_PROTECT_KEEP_MONTHLY", "6", "Backups: monthly copies for new volumes"},
	} {
		Register(Definition{
			Key: k.key, Category: CategoryRetention, Kind: KindInt, Default: k.def,
			Env: k.env, Apply: ApplyLive, CheckValue: intRangeCheck(1, 120),
			Title:       k.title,
			Description: "Retention written to a volume's policy when it is protected automatically. Existing policies are not changed.",
		})
	}
	Register(Definition{
		Key: KeyBackupRepoCheckIntervalHours, Category: CategoryRetention, Kind: KindInt, Default: "168",
		Env: "APP_BACKUP_REPO_CHECK_INTERVAL_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 8760),
		Title:       "Backups: incremental repository check interval (hours)",
		Description: "How often each incremental repository is pruned and partly read back. 0 turns it off.",
	})
	Register(Definition{
		Key: KeyBackupRepoCheckSubsets, Category: CategoryRetention, Kind: KindInt, Default: "10",
		Env: "APP_BACKUP_REPO_CHECK_SUBSETS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Backups: runs to read a whole repository",
		Description: "Each repository check reads one slice of this many, so all data is read after this many checks.",
	})
}
