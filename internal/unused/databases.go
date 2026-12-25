package unused

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// DatabaseUse is one reason a database must not be called unused.
type DatabaseUse struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Codes for DatabaseUse, stable for API and CLI callers.
const (
	UseNotRunning    = "not_running"
	UseLinkedApps    = "linked_apps"
	UseUncheckedApps = "apps_not_checked"
	UsePublicAccess  = "public_access"
	UseStack         = "managed_by_stack"
	UseRecord        = "in_use_by_feature"
	UseMentioned     = "named_elsewhere"
	UseBlocked       = "cannot_stop_now"
	UseTooNew        = "too_new"
	UseNotMeasured   = "connections_not_measured"
	UseConnections   = "connections_seen"
	UseWrites        = "writes_seen"
	UseOtherData     = "data_outside_backup"
	UseCheckFailed   = "check_failed"
)

// Database is a running database with no known use over the whole window.
type Database struct {
	Name       string `json:"name"`
	InstanceID string `json:"instance_id"`
	Engine     string `json:"engine"`
	Version    string `json:"version"`
	NodeID     string `json:"node_id,omitempty"`
	QuietDays  int    `json:"quiet_days"`
	// BackupTargetID and BackupSchedule are what the database has now; the schedule pauses while it is stopped.
	BackupTargetID string `json:"backup_target_id,omitempty"`
	BackupSchedule string `json:"backup_schedule,omitempty"`
	Why            string `json:"why"`
	// PlanID covers every field above, so a confirmed plan stops nothing else.
	PlanID string `json:"plan_id"`
}

// KeptDatabase is a database that is, or may be, in use.
type KeptDatabase struct {
	Name string        `json:"name"`
	Uses []DatabaseUse `json:"uses"`
}

// Seal fills Why and PlanID.
func (d Database) Seal() (Database, error) {
	// ref: 59a7c282a690
	d.Why = fmt.Sprintf("no app, stack or schedule uses it, and no client connected and nothing was written for %d days", d.QuietDays)
	d.PlanID = ""
	body, err := json.Marshal(d)
	if err != nil {
		return d, fmt.Errorf("unused: build plan id for %q: %w", d.Name, err)
	}
	sum := sha256.Sum256(body)
	d.PlanID = hex.EncodeToString(sum[:8])
	return d, nil
}

// Sample is one reading, or the peak of a rollup bucket of length Width that starts at At.
type Sample struct {
	At    time.Time
	Width time.Duration
	Peak  float64
}

// Span is a time range, such as one backup run.
type Span struct{ From, To time.Time }

const (
	// SampleBucket is the widest rollup bucket, so one sample may stand for this long.
	SampleBucket = time.Hour
	// maxSampleGap allows one missed bucket before the time counts as not measured.
	maxSampleGap = 2 * SampleBucket
	// backupConnections is what one of our own dumps opens; more than that is a client.
	backupConnections = 1
)

// Quiet returns why the measurements do not prove that nobody used the database
// since from, or nil when they do. fresh is the oldest the newest sample may be.
func Quiet(conns, writes []Sample, backups []Span, from, now time.Time, fresh time.Duration) []DatabaseUse {
	if !measured(conns, from, now, fresh) || !measured(writes, from, now, fresh) {
		return []DatabaseUse{{UseNotMeasured, "its connections were not measured for the whole time, so use by something else cannot be ruled out"}}
	}
	var out []DatabaseUse
	if at, seen := lastAbove(conns, func(s Sample) float64 {
		if duringBackup(s, backups) {
			return backupConnections
		}
		return 0
	}); seen {
		out = append(out, DatabaseUse{UseConnections, "a client was connected on " + at.UTC().Format(time.DateOnly)})
	}
	if at, seen := lastAbove(writes, func(Sample) float64 { return 0 }); seen {
		out = append(out, DatabaseUse{UseWrites, "data was written on " + at.UTC().Format(time.DateOnly)})
	}
	return out
}

// measured reports whether samples cover the range with at most a twentieth missing. They must be oldest first.
func measured(samples []Sample, from, now time.Time, fresh time.Duration) bool {
	if len(samples) == 0 || now.Sub(samples[len(samples)-1].At) > fresh {
		return false
	}
	missing, prev := time.Duration(0), from
	for _, s := range samples {
		if gap := s.At.Sub(prev); gap > maxSampleGap {
			missing += gap
		}
		prev = s.At
	}
	return missing <= now.Sub(from)/20
}

func lastAbove(samples []Sample, limit func(Sample) float64) (time.Time, bool) {
	for i := len(samples) - 1; i >= 0; i-- {
		if samples[i].Peak > limit(samples[i]) {
			return samples[i].At, true
		}
	}
	return time.Time{}, false
}

func duringBackup(s Sample, backups []Span) bool {
	// A wide bucket also covers time without a backup, so it never proves that the client was ours.
	if s.Width > time.Minute {
		return false
	}
	for _, b := range backups {
		if !s.At.Add(s.Width).Before(b.From) && !s.At.After(b.To) {
			return true
		}
	}
	return false
}
