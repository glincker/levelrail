package runtimesettings

// Setting keys for database read copies.
const (
	KeyDatabaseCopyMaxLagSeconds   = "databases.copy_max_lag_seconds"
	KeyDatabaseCopySlotMaxWALMB    = "databases.copy_slot_max_wal_mb"
	KeyDatabaseCopySlotFreePercent = "databases.copy_slot_free_percent"
)

func init() {
	// ref: f7faf24ef0d9
	registerLimit(Definition{
		Key: KeyDatabaseCopyMaxLagSeconds, Category: CategoryDeploys, Default: "30",
		Env: "LEVELRAIL_DB_COPY_MAX_LAG_SECONDS", Apply: ApplyLive,
		Title:       "Read copy maximum lag (seconds)",
		Description: "Past this replay lag a read copy stops serving reads and apps get the primary.",
	}, 1, 86400)
	registerLimit(Definition{
		Key: KeyDatabaseCopySlotMaxWALMB, Category: CategoryDeploys, Default: "4096",
		Env: "LEVELRAIL_PG_SLOT_MAX_WAL_MB", Apply: ApplyLive,
		Title:       "Read copy replication slot cap (MB)",
		Description: "WAL the primary keeps for a disconnected read copy. Past it the copy must be seeded again.",
	}, 64, 1048576)
	registerLimit(Definition{
		Key: KeyDatabaseCopySlotFreePercent, Category: CategoryDeploys, Default: "50",
		Env: "LEVELRAIL_PG_SLOT_WAL_FREE_PERCENT", Apply: ApplyLive,
		Title:       "Read copy replication slot cap (percent of free space)",
		Description: "The slot cap is lowered so retained WAL never exceeds this share of what the primary's volume can still hold.",
	}, 5, 90)
}
