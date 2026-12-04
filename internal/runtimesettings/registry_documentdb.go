package runtimesettings

import (
	"errors"
	"strings"
	"time"
)

// KeyDocumentDBToolImage names the helper image that dumps and restores DocumentDB databases.
const KeyDocumentDBToolImage = "backups.documentdb_tool_image"

// KeyDocumentDBUpgradeBackupHours is how old a verified backup may be when a DocumentDB release is changed by hand.
const KeyDocumentDBUpgradeBackupHours = "databases.documentdb_upgrade_backup_max_age_hours"

// KeyDatabaseVolumeChownTimeout bounds the one-shot helper that hands a database data volume to the engine user.
const KeyDatabaseVolumeChownTimeout = "databases.volume_chown_timeout"

const maxDocumentDBBackupAgeHours = 720

func init() {
	// ref: 9ca8f1bc9da1
	Register(Definition{
		Key: KeyDocumentDBUpgradeBackupHours, Category: CategoryRetention, Kind: KindInt, Default: "24",
		Env: "APP_DOCUMENTDB_UPGRADE_BACKUP_MAX_AGE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(1, maxDocumentDBBackupAgeHours),
		Title:       "DocumentDB upgrade backup age limit",
		Description: "Hours a verified backup stays recent enough to allow changing a DocumentDB release by hand.",
	})
	Register(Definition{
		Key: KeyDatabaseVolumeChownTimeout, Category: CategoryRetention, Kind: KindDuration, Default: "2m",
		Env: "APP_DATABASE_VOLUME_CHOWN_TIMEOUT", Apply: ApplyLive, CheckValue: checkChownTimeout,
		Title:       "Database volume ownership timeout",
		Description: "Longest time the one-shot helper may take to hand a restored or copied data volume to the database engine's user.",
	})
	Register(Definition{
		Key: KeyDocumentDBToolImage, Category: CategoryRetention, Kind: KindString, Default: "mongo:8.0.13@sha256:cf340b1e5283843c63eb12999922f20c463ae31285f746d30f05dcc21cd1d47c",
		Env: "APP_DOCUMENTDB_TOOL_IMAGE", Apply: ApplyLive,
		CheckValue:  checkToolImage,
		Title:       "DocumentDB backup tool image",
		Description: "Image with mongodump, mongorestore and mongosh used to back up and restore DocumentDB databases. Pin a tag or a digest.",
	})
}

func checkToolImage(canonical string) error {
	v := strings.TrimSpace(canonical)
	last := v[strings.LastIndex(v, "/")+1:]
	if strings.ContainsAny(v, " \t\n") || !strings.ContainsAny(last, ":@") || strings.HasSuffix(v, ":latest") {
		return errors.New("value must be an image pinned to a tag or digest, such as mongo:8.0.13")
	}
	return nil
}

func checkChownTimeout(canonical string) error {
	if d, err := ParseDuration(canonical); err != nil || d < time.Second || d > time.Hour {
		return errors.New("value must be between 1s and 1h")
	}
	return nil
}
