package runtimesettings

import (
	"context"
	"time"
)

// Keys for short-interval SQLite copies.
const (
	KeyBackupContinuousInterval    = "backup.sqlite_continuous_interval"
	KeyBackupContinuousMaxMB       = "backup.sqlite_continuous_max_mb"
	KeyBackupContinuousKeep        = "backup.sqlite_continuous_keep"
	KeyBackupContinuousTimeout     = "backup.sqlite_continuous_timeout"
	KeyBackupContinuousConcurrency = "backup.sqlite_continuous_concurrency"
)

// BackupContinuous is the live configuration of short-interval SQLite copies.
type BackupContinuous struct {
	Interval    time.Duration
	MaxBytes    int64
	Keep        int
	Timeout     time.Duration
	Concurrency int
}

// BackupContinuous resolves the live short-interval copy settings.
func (s *Service) BackupContinuous(ctx context.Context) BackupContinuous {
	// ref: 21af6b975a9b
	return BackupContinuous{
		Interval:    s.Duration(ctx, KeyBackupContinuousInterval),
		MaxBytes:    int64(s.Int(ctx, KeyBackupContinuousMaxMB)) << 20,
		Keep:        s.Int(ctx, KeyBackupContinuousKeep),
		Timeout:     s.Duration(ctx, KeyBackupContinuousTimeout),
		Concurrency: s.Int(ctx, KeyBackupContinuousConcurrency),
	}
}

func init() {
	Register(Definition{
		Key: KeyBackupContinuousInterval, Category: CategoryRetention, Kind: KindDuration, Default: "5m",
		Env: "APP_BACKUP_SQLITE_CONTINUOUS_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "SQLite copy interval",
		Description: "How often a volume with short-interval copies turned on is checked. A copy is written only when the database changed, so a restore can lose up to this long of writes.",
	})
	Register(Definition{
		Key: KeyBackupContinuousMaxMB, Category: CategoryRetention, Kind: KindInt, Default: "256",
		Env: "APP_BACKUP_SQLITE_CONTINUOUS_MAX_MB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 65536),
		Title:       "Largest database for short-interval copies (MB)",
		Description: "A database larger than this, counting its WAL, is not copied and the reason is shown on the schedule.",
	})
	Register(Definition{
		Key: KeyBackupContinuousKeep, Category: CategoryRetention, Kind: KindInt, Default: "24",
		Env: "APP_BACKUP_SQLITE_CONTINUOUS_KEEP", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Short-interval copies to keep",
		Description: "How many short-interval copies stay per volume. They are counted apart from scheduled backups; pinned ones are never removed.",
	})
	Register(Definition{
		Key: KeyBackupContinuousTimeout, Category: CategoryRetention, Kind: KindDuration, Default: "120s",
		Env: "APP_BACKUP_SQLITE_CONTINUOUS_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "SQLite copy time limit",
		Description: "A copy and its upload are stopped after this long.",
	})
	Register(Definition{
		Key: KeyBackupContinuousConcurrency, Category: CategoryRetention, Kind: KindInt, Default: "1",
		Env: "APP_BACKUP_SQLITE_CONTINUOUS_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 16),
		Title:       "SQLite copies at once",
		Description: "How many volumes are copied at the same time.",
	})
}
