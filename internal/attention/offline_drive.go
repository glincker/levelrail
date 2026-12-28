package attention

import "time"

// KindOfflineDriveStale is raised when the backup drive has not been seen for too long.
const KindOfflineDriveStale = "offline_drive_stale"

// OfflineDriveItem returns the one item for a drive unseen longer than after; unknown times raise nothing.
func OfflineDriveItem(path string, lastSeen, now time.Time, after time.Duration) []Item {
	// ref: b5664670ace2
	if path == "" || lastSeen.IsZero() || after <= 0 || now.Sub(lastSeen) <= after {
		return nil
	}
	it := NewItem(Warning, KindOfflineDriveStale, path, "The backup drive was last seen on "+lastSeen.UTC().Format(time.DateOnly)+".")
	it.Params = map[string]string{"path": path, "last_seen": lastSeen.UTC().Format(time.RFC3339)}
	it.Title = "The backup drive is out of date"
	it.Action = "Plug the drive in and mount it at its folder"
	it.Link = "/backups"
	it.Class = ClassIncident
	return []Item{it}
}
