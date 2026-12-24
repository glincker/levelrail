package runtimesettings

import (
	"context"
	"errors"
	"path/filepath"
	"time"
)

// Keys for the backup copy on a removable drive.
const (
	KeyOfflineDrivePath           = "offline_drive.path"
	KeyOfflineDriveInterval       = "offline_drive.interval"
	KeyOfflineDriveMaxAge         = "offline_drive.max_age"
	KeyOfflineDriveMinFreeMB      = "offline_drive.min_free_mb"
	KeyOfflineDriveUnseenAfter    = "offline_drive.unseen_after"
	KeyOfflineDriveNotifyInterval = "offline_drive.notify_interval"
	KeyOfflineDriveIDs            = "offline_drive.drive_ids"
	KeyOfflineDriveUnencrypted    = "offline_drive.allow_unencrypted"
	KeyOfflineDriveRetryBackoff   = "offline_drive.retry_backoff"
	KeyOfflineDriveRetryMax       = "offline_drive.retry_backoff_max"
	KeyOfflineDriveFailureNotice  = "offline_drive.failure_notice_after"
)

// OfflineDrive is the live configuration of the drive copy.
type OfflineDrive struct {
	Path           string
	Interval       time.Duration
	MaxAge         time.Duration
	MinFreeMB      int
	UnseenAfter    time.Duration
	NotifyInterval time.Duration

	DriveIDs         []string
	AllowUnencrypted bool
	RetryBackoff     time.Duration
	RetryBackoffMax  time.Duration
	FailureNotice    int
}

// OfflineDrive resolves the live drive copy settings.
func (s *Service) OfflineDrive(ctx context.Context) OfflineDrive {
	// ref: 5153e3e2aaf8
	return OfflineDrive{
		Path:           s.String(ctx, KeyOfflineDrivePath),
		Interval:       s.Duration(ctx, KeyOfflineDriveInterval),
		MaxAge:         s.Duration(ctx, KeyOfflineDriveMaxAge),
		MinFreeMB:      s.Int(ctx, KeyOfflineDriveMinFreeMB),
		UnseenAfter:    s.Duration(ctx, KeyOfflineDriveUnseenAfter),
		NotifyInterval: s.Duration(ctx, KeyOfflineDriveNotifyInterval),

		DriveIDs:         s.List(ctx, KeyOfflineDriveIDs),
		AllowUnencrypted: s.Bool(ctx, KeyOfflineDriveUnencrypted),
		RetryBackoff:     s.Duration(ctx, KeyOfflineDriveRetryBackoff),
		RetryBackoffMax:  s.Duration(ctx, KeyOfflineDriveRetryMax),
		FailureNotice:    s.Int(ctx, KeyOfflineDriveFailureNotice),
	}
}

func checkDrivePath(v string) error {
	if v != "" && (!filepath.IsAbs(v) || filepath.Clean(v) != v || v == string(filepath.Separator)) {
		return errors.New("value must be empty or a clean absolute folder path below /")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyOfflineDrivePath, Category: CategoryRetention, Kind: KindString, Default: "",
		Env: "APP_OFFLINE_DRIVE_PATH", Apply: ApplyLive, CheckValue: checkDrivePath,
		Risk: RiskWeakensSecurity, ReplaceIsWeaker: true,
		Title:       "Backup drive folder",
		Description: "Folder where a removable drive is mounted on this server. New backups are copied to it while it carries the marker written by backups drive init. Empty turns it off. Levelrail never formats or mounts the drive and deletes only its own unfinished files. Mount it with nodev,nosuid,noexec.",
	})
	Register(Definition{
		Key: KeyOfflineDriveIDs, Category: CategoryRetention, Kind: KindStringList, Default: "",
		Env: "APP_OFFLINE_DRIVE_IDS", Apply: ApplyLive, Risk: RiskWeakensSecurity, AdditionIsWeaker: true,
		Title:       "Approved backup drives",
		Description: "Ids of the drives that may receive backups, added by backups drive init. A drive with any other id gets nothing.",
	})
	Register(Definition{
		Key: KeyOfflineDriveUnencrypted, Category: CategoryRetention, Kind: KindBool, Default: "false",
		Env: "APP_OFFLINE_DRIVE_ALLOW_UNENCRYPTED", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Copy unencrypted backups to the drive",
		Description: "Off, only encrypted backups are copied, so a lost drive gives nothing away.",
	})
	Register(Definition{
		Key: KeyOfflineDriveRetryBackoff, Category: CategoryRetention, Kind: KindDuration, Default: "5m",
		Env: "APP_OFFLINE_DRIVE_RETRY_BACKOFF", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, 24*time.Hour),
		Title:       "Backup drive retry wait",
		Description: "Wait after a backup first fails to copy. It doubles after each further failure.",
	})
	Register(Definition{
		Key: KeyOfflineDriveRetryMax, Category: CategoryRetention, Kind: KindDuration, Default: "24h",
		Env: "APP_OFFLINE_DRIVE_RETRY_BACKOFF_MAX", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 168*time.Hour),
		Title:       "Backup drive longest retry wait",
		Description: "The retry wait never grows past this.",
	})
	Register(Definition{
		Key: KeyOfflineDriveFailureNotice, Category: CategoryRetention, Kind: KindInt, Default: "5",
		Env: "APP_OFFLINE_DRIVE_FAILURE_NOTICE_AFTER", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Backup drive failures before a notice",
		Description: "A notification is sent when one backup failed to copy this many times in a row.",
	})
	Register(Definition{
		Key: KeyOfflineDriveInterval, Category: CategoryRetention, Kind: KindDuration, Default: "1m",
		Env: "APP_OFFLINE_DRIVE_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Backup drive check interval",
		Description: "How often the drive is looked for and missing backups are copied.",
	})
	Register(Definition{
		Key: KeyOfflineDriveMaxAge, Category: CategoryRetention, Kind: KindDuration, Default: "168h",
		Env: "APP_OFFLINE_DRIVE_MAX_AGE", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 8760*time.Hour),
		Title:       "Backup drive copy window",
		Description: "Backups finished within this time are copied to the drive when they are not on it yet.",
	})
	Register(Definition{
		Key: KeyOfflineDriveMinFreeMB, Category: CategoryRetention, Kind: KindInt, Default: "512",
		Env: "APP_OFFLINE_DRIVE_MIN_FREE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 1<<20),
		Title:       "Backup drive free space to keep (MB)",
		Description: "A backup is not copied when it would leave less than this free on the drive.",
	})
	Register(Definition{
		Key: KeyOfflineDriveUnseenAfter, Category: CategoryRetention, Kind: KindDuration, Default: "168h",
		Env: "APP_OFFLINE_DRIVE_UNSEEN_AFTER", Apply: ApplyLive, CheckValue: durationRangeCheck(24*time.Hour, 8760*time.Hour),
		Title:       "Backup drive reminder after",
		Description: "A reminder is sent when the drive was not seen for this long, and again after the same time.",
	})
	Register(Definition{
		Key: KeyOfflineDriveNotifyInterval, Category: CategoryRetention, Kind: KindDuration, Default: "1h",
		Env: "APP_OFFLINE_DRIVE_NOTIFY_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 168*time.Hour),
		Title:       "Backup drive notice interval",
		Description: "Shortest time between two notifications about the backup drive.",
	})
}
