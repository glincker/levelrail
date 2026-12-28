package runtimesettings

import (
	"strconv"
	"time"
)

// Cloud drive backup target tunables. Env vars only seed the defaults; a saved value applies to the next request.
const (
	KeyBackupCloudRequestTimeout     = "backup.cloud_request_timeout"      //nolint:gosec // setting key, not a credential
	KeyBackupCloudIdleTimeout        = "backup.cloud_idle_timeout"         //nolint:gosec // setting key, not a credential
	KeyBackupCloudChunkSize          = "backup.cloud_chunk_size_bytes"     //nolint:gosec // setting key, not a credential
	KeyBackupCloudMaxEntries         = "backup.cloud_max_entries"          //nolint:gosec // setting key, not a credential
	KeyBackupCloudSignInTTL          = "backup.cloud_signin_ttl"           //nolint:gosec // setting key, not a credential
	KeyBackupCloudTokenCheckInterval = "backup.cloud_token_check_interval" //nolint:gosec // setting key, not a credential
)

func init() {
	// ref: a7f2099d954d
	durDef := func(key, env, def, title, desc string, lo, hi time.Duration) {
		Register(Definition{
			Key: key, Category: CategoryDeploys, Kind: KindDuration, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(lo, hi), Title: title, Description: desc,
		})
	}
	durDef(KeyBackupCloudRequestTimeout, "APP_BACKUP_CLOUD_REQUEST_TIMEOUT", "2m", "Cloud drive request timeout",
		"Overall cap for one small Google Drive, Dropbox or OneDrive call, from 1s to 1h.", time.Second, time.Hour)
	durDef(KeyBackupCloudIdleTimeout, "APP_BACKUP_CLOUD_IDLE_TIMEOUT", "1m", "Cloud drive idle timeout",
		"Longest stall in a cloud drive transfer before it is cancelled, from 1s to 1h.", time.Second, time.Hour)
	durDef(KeyBackupCloudSignInTTL, "APP_BACKUP_CLOUD_SIGNIN_TTL", "15m", "Cloud drive sign-in window",
		"How long a started cloud drive sign-in can still be finished, from 1m to 1h.", time.Minute, time.Hour)
	probeRange := durationRangeCheck(time.Hour, 30*24*time.Hour)
	Register(Definition{
		Key: KeyBackupCloudTokenCheckInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "24h",
		Env: "APP_BACKUP_CLOUD_TOKEN_CHECK_INTERVAL", Apply: ApplyLive, Title: "Cloud drive sign-in check",
		Description: "How often each cloud drive target is probed so a dead sign-in shows before a backup fails. From 1h to 720h, 0 turns it off.",
		CheckValue: func(v string) error {
			if d, err := time.ParseDuration(v); err == nil && d == 0 {
				return nil
			}
			return probeRange(v)
		},
	})
	registerLimit(Definition{
		Key: KeyBackupCloudChunkSize, Category: CategoryDeploys, Default: strconv.Itoa(10 << 20), Env: "APP_BACKUP_CLOUD_CHUNK_SIZE_BYTES", Apply: ApplyLive,
		Title:       "Cloud drive upload block size",
		Description: "Bytes sent per upload block and held in memory per running upload. Between 320 KiB and 100 MiB.",
	}, 320<<10, 100<<20)
	registerLimit(Definition{
		Key: KeyBackupCloudMaxEntries, Category: CategoryDeploys, Default: "100000", Env: "APP_BACKUP_CLOUD_MAX_ENTRIES", Apply: ApplyLive,
		Title:       "Cloud drive listing entry budget",
		Description: "Most files one cloud drive listing may return. Between 100 and 1000000.",
	}, 100, 1000000)
}
