package runtimesettings

import "time"

// Limits on the storage check of a backup target and on removing what it finds.
const (
	KeyBackupStorageOrphanMinAge  = "backup.storage_orphan_min_age"
	KeyBackupStorageMaxObjects    = "backup.storage_check_max_objects"
	KeyBackupStorageTimeLimit     = "backup.storage_check_time_limit"
	KeyBackupStorageCooldown      = "backup.storage_check_cooldown"
	KeyBackupStorageCleanMaxItems = "backup.storage_clean_max_items"
)

func init() {
	// ref: 16fc33407f00
	Register(Definition{
		Key: KeyBackupStorageOrphanMinAge, Category: CategoryRetention, Kind: KindDuration, Default: "48h",
		Env: "APP_BACKUP_STORAGE_ORPHAN_MIN_AGE", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 8760*time.Hour),
		Title:       "Youngest backup object whose failed delete may be repeated",
		Description: "How old a stored object must be before the storage check offers to repeat its failed delete, from 1h to 8760h. The next check or cleanup uses a changed value.",
	})
	Register(Definition{
		Key: KeyBackupStorageMaxObjects, Category: CategoryRetention, Kind: KindInt, Default: "100000",
		Env: "APP_BACKUP_STORAGE_CHECK_MAX_OBJECTS", Apply: ApplyLive, CheckValue: intRangeCheck(1000, 5000000),
		Title:       "Objects one storage check reads",
		Description: "Most objects one storage check of a backup target lists, from 1000 to 5000000. A check that reaches it is marked partial. Listing can be billed by the provider.",
	})
	Register(Definition{
		Key: KeyBackupStorageTimeLimit, Category: CategoryRetention, Kind: KindDuration, Default: "2m",
		Env: "APP_BACKUP_STORAGE_CHECK_TIME_LIMIT", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Storage check time limit",
		Description: "Longest one storage check of a backup target may run, from 10s to 1h. A check that reaches it is marked partial.",
	})
	Register(Definition{
		Key: KeyBackupStorageCooldown, Category: CategoryRetention, Kind: KindDuration, Default: "1m",
		Env: "APP_BACKUP_STORAGE_CHECK_COOLDOWN", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 24*time.Hour),
		Title:       "Wait between storage checks of one target",
		Description: "Shortest time between the starts of two storage checks of the same backup target, from 1s to 24h.",
	})
	Register(Definition{
		Key: KeyBackupStorageCleanMaxItems, Category: CategoryRetention, Kind: KindInt, Default: "100",
		Env: "APP_BACKUP_STORAGE_CLEAN_MAX_ITEMS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Items one storage cleanup removes",
		Description: "Most failed deletes one cleanup request repeats, from 1 to 1000. Run it again for the rest.",
	})
}
