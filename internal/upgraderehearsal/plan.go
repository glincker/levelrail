// Package upgraderehearsal rehearses a database major upgrade on a throwaway copy
// restored from the latest backup. It never addresses the source database.
package upgraderehearsal

import (
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// Refusal codes: why a rehearsal did not start.
const (
	RefusedEngine     = "engine_unsupported"
	RefusedPath       = "version_path"
	RefusedNoBackup   = "no_backup"
	RefusedStale      = "backup_stale"
	RefusedUnknown    = "size_unknown"
	RefusedDiskSpace  = "disk_headroom"
	headroomDataTimes = 2
)

// Refusal is one reason a rehearsal is not allowed to start.
type Refusal struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// Source describes the database being rehearsed. It is read, never acted on.
type Source struct {
	Name, Engine, Version string
}

// Input is everything the preconditions are decided from.
type Input struct {
	Source    Source
	ToVersion string
	// Backups is the source's backup history, in any order.
	Backups      []store.BackupHistory
	MaxBackupAge time.Duration
	// DataBytes and FreeBytes are the source data size and the scratch disk's free space; 0 data is unknown.
	DataBytes, FreeBytes int64
	Now                  time.Time
}

// Step is one stage of a rehearsal.
type Step string

// The stages, in the order they run. Cleanup runs whatever happened before it.
const (
	StepCreate  Step = "create_copy"
	StepRestore Step = "restore_backup"
	StepUpgrade Step = "upgrade"
	StepVerify  Step = "verify"
	StepCleanup Step = "cleanup"
)

// Plan is what a rehearsal would do, or why it will not.
type Plan struct {
	Source        Source    `json:"-"`
	ToVersion     string    `json:"to_version"`
	BackupID      string    `json:"backup_id,omitempty"`
	RequiredBytes int64     `json:"required_bytes,omitempty"`
	Steps         []Step    `json:"steps,omitempty"`
	Refusals      []Refusal `json:"refusals,omitempty"`

	backup store.BackupHistory
}

// Allowed reports whether the plan may run.
func (p Plan) Allowed() bool { return len(p.Refusals) == 0 && p.BackupID != "" }

// CheckPath decides whether from to to is a major upgrade that can be rehearsed.
func CheckPath(engine, from, to string) *Refusal {
	// ref: 123ab75ff401
	if database.IsMySQLFamily(engine) {
		if err := database.ValidateEngineVersion(engine, to); err != nil {
			return &Refusal{RefusedPath, err.Error()}
		}
		if err := database.CheckSeriesUpgrade(engine, from, to); err != nil {
			return &Refusal{RefusedPath, err.Error()}
		}
		return nil
	}
	if engine != store.EnginePostgres {
		return &Refusal{RefusedEngine, "only postgres, mysql and mariadb major upgrades can be rehearsed"}
	}
	if err := database.ValidateEngineVersion(engine, to); err != nil {
		return &Refusal{RefusedPath, err.Error()}
	}
	fromMajor, fromOK := database.LeadingMajor(from)
	toMajor, toOK := database.LeadingMajor(to)
	if !fromOK || !toOK {
		return &Refusal{RefusedPath, fmt.Sprintf("cannot compare %q with %q: use numeric versions", from, to)}
	}
	_, fromVariant, _ := database.ParsePostgresVariant(from)
	_, toVariant, _ := database.ParsePostgresVariant(to)
	if fromVariant != "" && toVariant != fromVariant {
		return &Refusal{RefusedPath, "the " + fromVariant + " image can only upgrade to the same image: the dump references its extensions"}
	}
	// The same major is a real path only when moving from plain Postgres to an extension image.
	if toMajor < fromMajor || (toMajor == fromMajor && (fromVariant != "" || toVariant == "")) {
		return &Refusal{RefusedPath, fmt.Sprintf("%s to %s is not a major upgrade", from, to)}
	}
	return nil
}

// BuildPlan checks every precondition and reports all refusals at once.
func BuildPlan(in Input) Plan {
	p := Plan{Source: in.Source, ToVersion: in.ToVersion}
	refuse := func(code, reason string) { p.Refusals = append(p.Refusals, Refusal{code, reason}) }

	if r := CheckPath(in.Source.Engine, in.Source.Version, in.ToVersion); r != nil {
		p.Refusals = append(p.Refusals, *r)
	}

	latest, finished, ok := latestBackup(in.Source.Name, in.Backups)
	switch {
	case !ok:
		refuse(RefusedNoBackup, "there is no successful backup to restore")
	case in.MaxBackupAge <= 0 || in.Now.Sub(finished) > in.MaxBackupAge:
		refuse(RefusedStale, fmt.Sprintf("the newest backup finished %s ago, the limit is %s: take a fresh one",
			in.Now.Sub(finished).Round(time.Minute), in.MaxBackupAge))
	default:
		p.BackupID, p.backup = latest.ID, latest
	}

	if in.DataBytes <= 0 {
		refuse(RefusedUnknown, "the source data size is unknown, so disk headroom cannot be checked")
	} else {
		// The copy holds the restored data, then the dump and the new cluster beside the staged backup.
		p.RequiredBytes = headroomDataTimes*in.DataBytes + max(latest.SizeBytes, 0)
		if in.FreeBytes < p.RequiredBytes {
			refuse(RefusedDiskSpace, fmt.Sprintf("the copy needs %d bytes free, %d are available", p.RequiredBytes, in.FreeBytes))
		}
	}

	if len(p.Refusals) == 0 {
		p.Steps = []Step{StepCreate, StepRestore, StepUpgrade, StepVerify, StepCleanup}
	}
	return p
}

// latestBackup returns the most recently finished successful backup of the database.
func latestBackup(name string, history []store.BackupHistory) (best store.BackupHistory, at time.Time, ok bool) {
	for _, h := range history {
		if h.DatabaseName != name || h.Status != store.BackupStatusSucceeded ||
			(h.ResourceKind != "" && h.ResourceKind != store.BackupResourceKindDatabase) {
			continue
		}
		t, err := time.Parse(time.RFC3339, h.FinishedAt)
		if err != nil || (ok && !t.After(at)) {
			continue
		}
		best, at, ok = h, t, true
	}
	return best, at, ok
}
