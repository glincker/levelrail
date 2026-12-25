package runtimesettings

import (
	"context"
	"time"
)

// Registered keys for the index check after a database image sorts text differently.
const (
	KeyDBCollationCheckHours       = "databases.collation_check_hours"
	KeyDBCollationDatabasesPerPass = "databases.collation_databases_per_pass"
	KeyDBCollationDiskPercent      = "databases.collation_disk_percent"
	KeyDBCollationIndexMinutes     = "databases.collation_index_minutes"
	KeyDBCollationLockWaitSeconds  = "databases.collation_lock_wait_seconds"
	KeyDBCollationMaxListed        = "databases.collation_max_listed"
	KeyDBCollationMinFreeMB        = "databases.collation_min_free_mb"
	KeyDBCollationTimeoutSeconds   = "databases.collation_timeout_seconds"
)

func init() {
	// ref: fc0d70ae665f
	def := func(key, env, dflt, title, desc string, lo, hi int) {
		registerLimit(Definition{Key: key, Category: CategoryObservability, Default: dflt, Env: env, Apply: ApplyLive,
			Title: title, Description: desc}, lo, hi)
	}
	def(KeyDBCollationCheckHours, "APP_DATABASES_COLLATION_CHECK_HOURS", "24", "Text index check: interval (hours)",
		"How often Postgres databases are checked for indexes whose sorting rules changed with the image. 0 turns the background check off. From 0 to 720.", 0, 720)
	def(KeyDBCollationDatabasesPerPass, "APP_DATABASES_COLLATION_DATABASES_PER_PASS", "50", "Text index check: databases per pass",
		"Most database servers one background check reads. From 1 to 1000.", 1, 1000)
	def(KeyDBCollationDiskPercent, "APP_DATABASES_COLLATION_DISK_PERCENT", "300", "Index rebuild: free space (percent)",
		"Free disk space needed before an index is rebuilt, as a share of its size. The copy, its write log and sorting all need room. From 100 to 1000.", 100, 1000)
	def(KeyDBCollationIndexMinutes, "APP_DATABASES_COLLATION_INDEX_MINUTES", "360", "Index rebuild: time limit per index (minutes)",
		"A rebuild of one index that takes longer is cancelled and cleaned up. From 1 to 10080.", 1, 10080)
	def(KeyDBCollationLockWaitSeconds, "APP_DATABASES_COLLATION_LOCK_WAIT_SECONDS", "300", "Index rebuild: lock wait (seconds)",
		"How long a rebuild waits for older transactions on the table before it moves on. From 1 to 86400.", 1, 86400)
	def(KeyDBCollationMaxListed, "APP_DATABASES_COLLATION_MAX_LISTED", "200", "Text index check: indexes listed",
		"Most indexes one answer lists. The totals always count all of them. From 10 to 5000.", 10, 5000)
	def(KeyDBCollationMinFreeMB, "APP_DATABASES_COLLATION_MIN_FREE_MB", "1024", "Index rebuild: space left over (MB)",
		"Free disk space that must stay on top of what a rebuild needs. From 0 to 1048576.", 0, 1048576)
	def(KeyDBCollationTimeoutSeconds, "APP_DATABASES_COLLATION_TIMEOUT_SECONDS", "60", "Text index check: time limit (seconds)",
		"Longest one reading may run, the count of duplicates included. From 5 to 3600.", 5, 3600)
}

// DBCollationSettings are the index check's values.
type DBCollationSettings struct {
	CheckEvery   time.Duration
	PerPass      int
	DiskPercent  int
	IndexTimeout time.Duration
	LockWait     time.Duration
	MaxListed    int
	MinFreeBytes int64
	ReadLimit    time.Duration
}

// DBCollation reads every index check setting.
func (s *Service) DBCollation(ctx context.Context) DBCollationSettings {
	return DBCollationSettings{
		CheckEvery:   time.Duration(s.Limit(ctx, KeyDBCollationCheckHours)) * time.Hour,
		PerPass:      s.Limit(ctx, KeyDBCollationDatabasesPerPass),
		DiskPercent:  s.Limit(ctx, KeyDBCollationDiskPercent),
		IndexTimeout: time.Duration(s.Limit(ctx, KeyDBCollationIndexMinutes)) * time.Minute,
		LockWait:     time.Duration(s.Limit(ctx, KeyDBCollationLockWaitSeconds)) * time.Second,
		MaxListed:    s.Limit(ctx, KeyDBCollationMaxListed),
		MinFreeBytes: int64(s.Limit(ctx, KeyDBCollationMinFreeMB)) << 20,
		ReadLimit:    time.Duration(s.Limit(ctx, KeyDBCollationTimeoutSeconds)) * time.Second,
	}
}
