package backup

import (
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// StaleDrills lists resources that have a succeeded backup but no passed
// restore drill within window. A zero window turns the check off. A resource
// whose newest backup is itself younger than window is not yet overdue.
// skip, when set, drops rows whose newest backup sits on a target a drill
// cannot read back (local or agent), and each resource is listed once.
func StaleDrills(rows []ResourceHealth, now time.Time, window time.Duration, skip func(targetID string) bool) []FailedDrill {
	// ref: 73b6fa10dfcb
	if window <= 0 {
		return nil
	}
	var out []FailedDrill
	seen := map[string]bool{}
	for _, h := range rows {
		if h.LastBackup == nil {
			continue
		}
		if skip != nil && skip(h.LastBackup.TargetID) {
			continue
		}
		name := h.ResourceName
		if h.Kind == store.BackupResourceKindVolume {
			name = h.AppName + "/" + h.ResourceName
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		var verified time.Time
		if h.LastVerifiedRestore != nil {
			verified, _ = time.Parse(time.RFC3339, h.LastVerifiedRestore.At)
		}
		if !verified.IsZero() && now.Sub(verified) <= window {
			continue
		}
		// Never verified: wait a full window after the newest backup before alerting.
		if verified.IsZero() {
			if at, err := time.Parse(time.RFC3339, h.LastBackup.At); err == nil && now.Sub(at) < window {
				continue
			}
		}
		reason := "no passed restore drill in the last " + window.String()
		out = append(out, FailedDrill{Resource: name, Reason: reason, At: now.UTC().Format(time.RFC3339)})
	}
	return out
}

// RPO is the age of the newest succeeded backup, the data a restore would lose.
func RPO(h ResourceHealth, now time.Time) (time.Duration, bool) {
	if h.LastBackup == nil {
		return 0, false
	}
	at, err := time.Parse(time.RFC3339, h.LastBackup.At)
	if err != nil {
		return 0, false
	}
	return now.Sub(at), true
}
