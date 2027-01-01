// Package recoveryproof derives, from backup, drill and restore records only, how long a
// recovery has been proven to take and how much data it has been proven to keep. It never estimates.
package recoveryproof

import (
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// State of one database or app. Only StateProven may be shown as good.
type State string

// States from best to worst.
const (
	StateProven State = "proven"
	// StateStale has evidence older than a threshold.
	StateStale State = "stale"
	// StateNotProven lacks evidence for the recovery time or the data loss window.
	StateNotProven State = "not_proven"
	// StateFailed means a restore attempt failed after the newest passed one.
	StateFailed State = "failed"
)

// Source names the kind of record that measured a recovery time.
type Source string

// Evidence sources.
const (
	SourceDrill   Source = "restore_drill"
	SourceRestore Source = "verified_restore"
)

// BasisSumOfSeparate marks an app time added up from restores measured one at a time, not end to end.
const BasisSumOfSeparate = "sum_of_separate_restores"

// BasisMeasured marks a time taken straight from one restore record.
const BasisMeasured = "measured"

// Resource identifies one database, or one named volume of an app.
type Resource struct {
	// Kind is store.BackupResourceKindDatabase or store.BackupResourceKindVolume.
	Kind string
	// App is the owning app of a volume, empty for a database.
	App  string
	Name string
	// Since drops evidence started before it, so a recreated resource does not inherit proof. Zero keeps all.
	Since time.Time
}

// Records are the stored rows evidence is read from. Rows of other resources are ignored.
type Records struct {
	Backups       []store.BackupHistory
	Drills        []store.BackupDrill
	Restores      []store.RestoreHistory
	Verifications []store.RestoreVerification
}

// RecoveryTime is the measured duration of the newest passed restore.
type RecoveryTime struct {
	Duration time.Duration
	At       time.Time
	Source   Source
	RunID    string
}

// DataWindow is the data a recovery would lose if it used the newest backup proven restorable.
type DataWindow struct {
	Window   time.Duration
	BackupID string
	BackupAt time.Time
	ProvenAt time.Time
}

// Proof is the verdict for one resource. A nil figure is not proven.
type Proof struct {
	Resource Resource
	State    State
	Recovery *RecoveryTime
	Data     *DataWindow
	// RecoveryStale and DataStale say which figure passed its threshold.
	RecoveryStale bool
	DataStale     bool
	// LastFailedAt is set when StateFailed.
	LastFailedAt time.Time
}

type attempt struct {
	passed   bool
	source   Source
	runID    string
	backupID string
	started  time.Time
	finished time.Time
	duration time.Duration
}

// Evaluate returns the proof for one resource as of now.
func Evaluate(r Resource, rec Records, th Thresholds, now time.Time) Proof {
	// ref: a6e3a510e443
	p := Proof{Resource: r, State: StateNotProven}
	backups := map[string]time.Time{}
	for _, b := range rec.Backups {
		if b.Status != store.BackupStatusSucceeded || b.Empty || !r.owns(b.ResourceKind, b.DatabaseName, b.ServiceName, b.VolumeName) {
			continue
		}
		if at, ok := parse(b.StartedAt); ok && !at.Before(r.Since) {
			backups[b.ID] = at
		}
	}

	var newestPass, newestTimed, newestFail attempt
	for _, a := range attempts(r, rec) {
		if !a.passed {
			if a.started.After(newestFail.started) {
				newestFail = a
			}
			continue
		}
		if a.started.After(newestPass.started) {
			newestPass = a
		}
		if a.duration > 0 && a.started.After(newestTimed.started) {
			newestTimed = a
		}
		at, ok := backups[a.backupID]
		if ok && (p.Data == nil || at.After(p.Data.BackupAt) || at.Equal(p.Data.BackupAt) && a.finished.After(p.Data.ProvenAt)) {
			p.Data = &DataWindow{Window: age(now, at), BackupID: a.backupID, BackupAt: at, ProvenAt: a.finished}
		}
	}
	if newestTimed.duration > 0 {
		p.Recovery = &RecoveryTime{Duration: newestTimed.duration, At: newestTimed.finished, Source: newestTimed.source, RunID: newestTimed.runID}
		p.RecoveryStale = th.MaxProofAge > 0 && age(now, newestTimed.finished) > th.MaxProofAge
	}
	p.DataStale = p.Data != nil && th.MaxDataAge > 0 && p.Data.Window > th.MaxDataAge

	switch {
	case newestFail.started.After(newestPass.started):
		p.State, p.LastFailedAt = StateFailed, newestFail.finished
	case p.Recovery == nil || p.Data == nil:
		p.State = StateNotProven
	case p.RecoveryStale || p.DataStale:
		p.State = StateStale
	default:
		p.State = StateProven
	}
	return p
}

// attempts lists the finished drills and verified restores of r. Running and canceled runs prove nothing.
func attempts(r Resource, rec Records) []attempt {
	var out []attempt
	add := func(a attempt, startedAt, finishedAt string) {
		started, ok := parse(startedAt)
		finished, done := parse(finishedAt)
		if !ok || !done || started.Before(r.Since) {
			return
		}
		a.started, a.finished = started, finished
		out = append(out, a)
	}
	for _, d := range rec.Drills {
		if !r.owns(d.ResourceKind, d.DatabaseName, d.ServiceName, d.VolumeName) {
			continue
		}
		if d.Status != store.DrillStatusPassed && d.Status != store.DrillStatusFailed {
			continue
		}
		add(attempt{
			passed: d.Status == store.DrillStatusPassed && d.RestoreOK, source: SourceDrill, runID: d.ID,
			backupID: d.BackupHistoryID, duration: time.Duration(d.DurationMS) * time.Millisecond,
		}, d.StartedAt, d.FinishedAt)
	}
	reports := make(map[string]store.RestoreVerification, len(rec.Verifications))
	for _, v := range rec.Verifications {
		reports[v.RestoreHistoryID] = v
	}
	for _, h := range rec.Restores {
		v, ok := reports[h.ID]
		if !ok || !r.owns(h.ResourceKind, h.DatabaseName, h.ServiceName, h.VolumeName) {
			continue
		}
		passed := h.Status == store.BackupStatusSucceeded && v.Verdict == store.RestoreVerdictPass &&
			v.ChecksumState != store.RestoreChecksumMismatch
		if !passed && v.Verdict != store.RestoreVerdictFail && h.Status != store.BackupStatusFailed {
			continue
		}
		add(attempt{
			passed: passed, source: SourceRestore, runID: h.ID,
			backupID: h.BackupHistoryID, duration: time.Duration(v.DurationMS) * time.Millisecond,
		}, h.StartedAt, h.FinishedAt)
	}
	return out
}

func (r Resource) owns(kind, database, service, volume string) bool {
	if r.Kind == store.BackupResourceKindVolume {
		return kind == r.Kind && service == r.App && volume == r.Name
	}
	return (kind == "" || kind == store.BackupResourceKindDatabase) && database == r.Name
}

func parse(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

// age is now minus at, never negative, so a skewed clock cannot produce a negative window.
func age(now, at time.Time) time.Duration {
	return max(now.Sub(at), 0)
}
