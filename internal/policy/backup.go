package policy

import (
	"fmt"
	"strings"
	"time"
)

// BackupResource is one piece of app data (a volume or an attached database)
// and when its last successful backup finished. A zero LastSuccess means none.
type BackupResource struct {
	Name        string
	LastSuccess time.Time
}

// BackupState is what the backup rule judges. Nil on the Subject means no
// check ran, which passes; an app with no data has no Resources.
type BackupState struct {
	Resources []BackupResource
	// WindowHours is the default window, used when the rule sets no limit.
	WindowHours float64
	Now         time.Time
	// Proofs and ProofWindowHours feed the proven restore rule: the same
	// resources, each with the finish of its newest passed restore drill.
	Proofs           []BackupResource
	ProofWindowHours float64
	// Rehearsal feeds the rehearsal rule; nil means no check ran, which that rule refuses.
	Rehearsal *RehearsalState
}

func evalBackup(r Rule, s Subject) []Violation {
	// ref: 973db27e8a86
	b := s.Backup
	if b == nil || len(b.Resources) == 0 {
		return nil
	}
	hours := b.WindowHours
	if r.Limit > 0 {
		hours = r.Limit
	}
	now := b.Now
	if now.IsZero() {
		now = time.Now()
	}
	window := time.Duration(hours * float64(time.Hour))
	var missing []string
	for _, res := range b.Resources {
		if res.LastSuccess.IsZero() || now.Sub(res.LastSuccess) > window {
			missing = append(missing, res.Name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	list := strings.Join(missing, ", ")
	return []Violation{{Code: CodeBackupRequired,
		Message:    fmt.Sprintf("no successful backup within the last %g hours for: %s", hours, list),
		NextAction: "Create a backup of " + list + " from the app's Backups tab (or the backups API), wait for it to succeed, then deploy again."}}
}
