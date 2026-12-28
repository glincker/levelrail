package policy

import (
	"fmt"
	"strings"
	"time"
)

// RehearsalState is what the rehearsal rule judges: each linked managed
// database with the finish of its newest drill, zero unless that drill restored.
type RehearsalState struct {
	Databases []BackupResource
	// WindowHours is the default window, used when the rule sets no limit.
	WindowHours float64
	Now         time.Time
	// Unknown says why the answer could not be found, which refuses the release.
	Unknown string
}

const rehearseNow = "Rehearse now with levelrail-cli apps rehearse <app> --from-backup (or POST /api/v1/apps/<app>/migration-rehearsals with {\"source\":\"backup\"}), wait for the restore to pass, then deploy again."

// evalRehearsal fails closed: an answer that is missing or unknown refuses.
func evalRehearsal(r Rule, s Subject) []Violation {
	// ref: bd86f60dc55a
	var st *RehearsalState
	if s.Backup != nil {
		st = s.Backup.Rehearsal
	}
	refuse := func(msg, next string) []Violation {
		return []Violation{{Code: CodeRehearsalRequired, Message: msg, NextAction: next}}
	}
	if st == nil {
		return refuse("whether the database backup was rehearsed could not be checked", rehearseNow)
	}
	if st.Unknown != "" {
		return refuse("whether the database backup was rehearsed is unknown: "+st.Unknown, "Fix that, then deploy again. "+rehearseNow)
	}
	hours := st.WindowHours
	if r.Limit > 0 {
		hours = r.Limit
	}
	now := st.Now
	if now.IsZero() {
		now = time.Now()
	}
	window := time.Duration(hours * float64(time.Hour))
	var missing []string
	for _, d := range st.Databases {
		if d.LastSuccess.IsZero() || now.Sub(d.LastSuccess) > window {
			missing = append(missing, d.Name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return refuse(fmt.Sprintf("no passed restore rehearsal within the last %g hours for database: %s", hours, strings.Join(missing, ", ")), rehearseNow)
}
