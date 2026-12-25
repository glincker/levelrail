package backup

import (
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/cpbackup"
)

// What a stored object belongs to, read from the form of its key.
const (
	StorageKindDatabaseDump = "database_dump"
	StorageKindVolume       = "volume"
	StorageKindCompose      = "compose_database"
	StorageKindBaseBackup   = "base_backup"
	StorageKindLogShipping  = "point_in_time_logs"
	StorageKindControlPlane = "control_plane"
	StorageKindLogArchive   = "log_archive"
	StorageKindMail         = "mail"
	StorageKindBucketData   = "app_bucket"
	StorageKindBuildCache   = "build_cache"
	StorageKindIncremental  = "incremental_repository"
	StorageKindProbe        = "test_objects"
	StorageKindCopyManifest = "copy_manifest"
	StorageKindOther        = "other"
)

const keyStamp = `\d{8}T\d{6}Z`

var (
	dumpKeyForm    = regexp.MustCompile(`^([^/]+)/([^/]+)-` + keyStamp + `-[^/]+\.dump(\.[a-z]+)*$`)
	volumeKeyForm  = regexp.MustCompile(`^volumes/([^/]+)/([^/]+)/(~continuous/)?` + keyStamp + `-[^/]+\.(tar|db)(\.[a-z]+)*$`)
	composeKeyForm = regexp.MustCompile(`^compose/([^/]+)/([^/]+)/[^/]+-` + keyStamp + `-[^/]+\.dump(\.[a-z]+)*$`)
	baseKeyForm    = regexp.MustCompile(`^([^/]+)/base-` + keyStamp + `\.tar$`)
	mailKeyForm    = regexp.MustCompile(`(^|/)(mail-[^/]+\.(tar\.zst\.age|manifest\.json)|(backups|archive|exports)/.+\.(tar\.zst\.age|mbox\.zst\.age|zip\.age))$`)
)

// classifyStorageKey names what a key belongs to. It drives the usage breakdown only: whether an object
// may be removed is decided by this installation's own records, never by the form of the key.
func classifyStorageKey(key string) (kind, resource string) {
	// ref: 60612d2a82aa
	switch {
	case strings.HasPrefix(key, resticRepoDir+"/"):
		return StorageKindIncremental, ""
	case strings.HasPrefix(key, cpbackup.Prefix+"/"), strings.HasPrefix(key, cpbackup.EscrowPrefix+"/"):
		return StorageKindControlPlane, ""
	case strings.HasPrefix(key, DrillObjectPrefix), strings.HasPrefix(key, ".protection-probe/"), strings.Contains(key, ".probe/"):
		return StorageKindProbe, ""
	case strings.HasPrefix(key, "buckets/"):
		return StorageKindBucketData, strings.SplitN(strings.TrimPrefix(key, "buckets/"), "/", 2)[0]
	case strings.HasPrefix(key, "build-cache/"):
		return StorageKindBuildCache, strings.SplitN(strings.TrimPrefix(key, "build-cache/"), "/", 2)[0]
	case strings.HasSuffix(key, ".ndjson.gz"), strings.HasSuffix(key, ".ndjson"):
		return StorageKindLogArchive, ""
	case mailKeyForm.MatchString(key):
		return StorageKindMail, ""
	case strings.HasSuffix(key, CopyManifestSuffix):
		return StorageKindCopyManifest, ""
	}
	if m := volumeKeyForm.FindStringSubmatch(key); m != nil {
		return StorageKindVolume, m[1] + "/" + m[2]
	}
	if m := composeKeyForm.FindStringSubmatch(key); m != nil {
		return StorageKindCompose, m[1] + "/" + m[2]
	}
	if i := strings.Index(key, "/wal/"); i > 0 {
		return StorageKindLogShipping, key[:i]
	}
	if i := strings.Index(key, "/binlog/"); i > 0 {
		return StorageKindLogShipping, key[:i]
	}
	if strings.Contains(key, "/oplog/") {
		return StorageKindLogShipping, strings.SplitN(key, "/", 2)[0]
	}
	if m := baseKeyForm.FindStringSubmatch(key); m != nil {
		return StorageKindBaseBackup, m[1]
	}
	if m := dumpKeyForm.FindStringSubmatch(key); m != nil && m[1] == m[2] {
		return StorageKindDatabaseDump, m[1]
	}
	return StorageKindOther, ""
}

// backupShaped is true for the kinds Levelrail names itself and records in a backup table.
func backupShaped(kind string) bool {
	switch kind {
	case StorageKindDatabaseDump, StorageKindVolume, StorageKindCompose, StorageKindBaseBackup:
		return true
	}
	return false
}
