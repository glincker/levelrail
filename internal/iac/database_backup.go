package iac

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/kit/cronexpr"
)

// databaseBackup is the spec.backup block of a Database document. It names a
// backup target; the target itself (credentials, bucket) is made outside files.
type databaseBackup struct {
	Target     string `yaml:"target"`
	Schedule   string `yaml:"schedule"`
	Retain     int    `yaml:"retain"`
	RetainDays int    `yaml:"retain_days"`
}

type wireBackupTarget struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Provider           string `json:"provider"`
	Endpoint           string `json:"endpoint"`
	Region             string `json:"region"`
	Bucket             string `json:"bucket"`
	HostKey            string `json:"host_key"`
	ShareID            string `json:"share_id"`
	EncryptDumps       bool   `json:"encrypt_dumps"`
	IncrementalVolumes bool   `json:"incremental_volumes"`
	UsesConnection     bool   `json:"uses_connection"`
	ConnectionRef      string `json:"connection_ref"`
}

// buildDatabaseBackup validates the block and returns its plan fields.
func buildDatabaseBackup(b *databaseBackup, s *issueSink) map[string]any {
	if b.Target == "" {
		s.at("spec.backup.target", "target is required: the name of an existing backup target")
	}
	if b.Schedule == "" {
		s.at("spec.backup.schedule", "schedule is required")
	} else if err := cronexpr.Validate(b.Schedule, time.UTC, time.Now()); err != nil {
		s.at("spec.backup.schedule", "invalid schedule: %v", err)
	}
	if b.Retain < 0 || b.RetainDays < 0 {
		s.at("spec.backup", "retain and retain_days must not be negative")
	}
	out := map[string]any{"target": b.Target, "schedule": b.Schedule}
	if b.Retain > 0 {
		out["retain"] = b.Retain
	}
	if b.RetainDays > 0 {
		out["retain_days"] = b.RetainDays
	}
	return out
}

// backupTargets reads targets once, only when a document names one.
func (l loader) backupTargets(ctx context.Context, res []*Resource) error {
	for _, r := range res {
		if r.Kind != KindBackupTarget && !needsBackupTargets(r) {
			continue
		}
		var all []wireBackupTarget
		if err := l.fetch(ctx, "backup-targets", "list backup targets", "/api/v1/backup-targets", &all); err != nil {
			return err
		}
		for _, t := range all {
			if _, seen := l.st.backupTargets[t.Name]; seen {
				l.st.backupTargetDupes[t.Name] = true
			}
			l.st.backupTargets[t.Name] = t
			l.st.backupTargetNames[t.ID] = t.Name
		}
		return nil
	}
	return nil
}

func backupField(f map[string]any) map[string]any {
	m, _ := f["backup"].(map[string]any)
	return m
}

// planBackup returns the field changes for a declared schedule against the
// live database. Retention left undeclared keeps the server default; removing
// a schedule is not done from files.
func (p *planner) planBackup(r *Resource, live *wireDatabase) (changes []FieldChange, ok bool) {
	want := backupField(r.Fields)
	if want == nil {
		return nil, true
	}
	if err, denied := p.st.denied["backup-targets"]; denied {
		it := p.add(r, ActionError, nil, nil, nil)
		it.Code, it.Reason = CodePermissionDenied, "backup targets are not readable: "+err.Error()
		it.Denied = !IsUnavailable(err)
		return nil, false
	}
	target, _ := want["target"].(string)
	_, known := p.st.backupTargets[target]
	if _, declared := p.byKey[resourceKey(KindBackupTarget, "", target)]; !known && !declared {
		p.failCode(r, CodeInvalidDocument, "backup target %q does not exist; create it first (backup-targets)", target)
		return nil, false
	}
	schedule, _ := want["schedule"].(string)
	retain, _ := want["retain"].(int)
	days, _ := want["retain_days"].(int)
	var liveTarget, liveSchedule string
	var liveRetain, liveDays int
	if live != nil {
		liveTarget, liveSchedule = p.st.backupTargetNames[live.BackupTargetID], live.BackupSchedule
		liveRetain, liveDays = live.BackupRetain, live.BackupRetainDays
	}
	add := func(path, old, val string) {
		op := OpChange
		if old == "" {
			op = OpAdd
		}
		changes = append(changes, FieldChange{Path: path, Op: op, Old: old, New: val})
	}
	if target != liveTarget {
		add("backup.target", liveTarget, target)
	}
	if schedule != liveSchedule {
		add("backup.schedule", liveSchedule, schedule)
	}
	if retain > 0 && retain != liveRetain {
		add("backup.retain", zeroEmpty(liveRetain), strconv.Itoa(retain))
	}
	if days > 0 && days != liveDays {
		add("backup.retain_days", zeroEmpty(liveDays), strconv.Itoa(days))
	}
	return changes, true
}

func zeroEmpty(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// setDatabaseBackup uses the route the CLI and dashboard use. Retention left
// at zero is sent as the live value so a schedule change keeps it.
func (x *executor) setDatabaseBackup(ctx context.Context, db string, want map[string]any, live *wireDatabase) error {
	targetName, _ := want["target"].(string)
	id := x.st.backupTargets[targetName].ID
	retain, _ := want["retain"].(int)
	days, _ := want["retain_days"].(int)
	if live != nil {
		if retain == 0 {
			retain = live.BackupRetain
		}
		if days == 0 {
			days = live.BackupRetainDays
		}
	}
	body := map[string]any{"target_id": id, "schedule": want["schedule"]}
	if retain > 0 {
		body["retain"] = retain
	}
	if days > 0 {
		body["retain_days"] = days
	}
	return x.do(ctx, http.MethodPut, "/api/v1/databases/"+esc(db)+"/backup-schedule", body, nil)
}

// loadBackupTargets reads target names for an export. A caller that cannot read
// them gets a warning and the schedule is left out, never a half described one.
func (e *exporter) loadBackupTargets(ctx context.Context, l loader) {
	scheduled := false
	for _, db := range e.st.databases {
		if db.BackupSchedule != "" {
			scheduled = true
		}
	}
	if !scheduled {
		return
	}
	var all []wireBackupTarget
	if err := l.get(ctx, "/api/v1/backup-targets", &all); err != nil {
		e.warns = append(e.warns, "backup schedules were left out: backup targets could not be read")
		return
	}
	for _, t := range all {
		e.st.backupTargetNames[t.ID] = t.Name
	}
}

func (e *exporter) backupTargetName(id string) string { return e.st.backupTargetNames[id] }
