package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// backupScanLimit bounds how many recent history rows are read per resource
// while looking for the newest success.
const backupScanLimit = 50

func backupRuleOn(set policy.Set) bool {
	// ref: acf7b49c281d
	r, ok := set[policy.RuleRequireBackup]
	return ok && (r.Mode == policy.ModeWarn || r.Mode == policy.ModeEnforce)
}

// newestSuccess returns the finish time of the latest succeeded backup, or zero.
func newestSuccess(rows []store.BackupHistory) time.Time {
	var best time.Time
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		ts := h.FinishedAt
		if ts == "" {
			ts = h.StartedAt
		}
		t, err := time.Parse(time.RFC3339, ts)
		if err == nil && t.After(best) {
			best = t
		}
	}
	return best
}

// backupState lists the app's data (writable volumes and the attached
// database) with each one's newest successful backup. It returns nil when the
// rule is off. A history read error leaves that resource unprotected, so the
// rule fails closed.
func (rt *Router) backupState(ctx context.Context, set policy.Set, svc store.DesiredService) *policy.BackupState {
	proofOn := provenRestoreRuleOn(set)
	rehearsalOn := rehearsalRuleOn(set)
	if !backupRuleOn(set) && !proofOn && !rehearsalOn {
		return nil
	}
	st := &policy.BackupState{Now: time.Now()}
	if proofOn {
		rt.provenRestoreState(ctx, st, svc)
	}
	if rehearsalOn {
		st.Rehearsal = rt.rehearsalState(ctx, svc, st.Now)
	}
	if !backupRuleOn(set) {
		return st
	}
	if rs := rt.RuntimeSettings(); rs != nil {
		st.WindowHours = float64(rs.Int(ctx, runtimesettings.KeyPolicyBackupWindowHours))
	}
	if st.WindowHours <= 0 {
		st.WindowHours = 24
	}
	for _, v := range svc.Volumes {
		// History is keyed by the logical name, not the Docker volume name.
		logical, owned := ownedVolume(svc, v)
		if v.ReadOnly || !owned {
			continue
		}
		res := policy.BackupResource{Name: "volume " + logical}
		if rt.serviceVolumeBackupHistory != nil {
			rows, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, svc.Name, logical, backupScanLimit, nil)
			if err != nil {
				rt.logger.Warn("api: deploy policy: volume backup history", slog.String("name", svc.Name), slog.Any("error", err))
			}
			res.LastSuccess = newestSuccess(rows)
		}
		st.Resources = append(st.Resources, res)
	}
	if att := svc.DatabaseAttachment; att != nil && att.DatabaseName != "" {
		res := policy.BackupResource{Name: "database " + att.DatabaseName}
		if rt.backupHistory != nil {
			rows, err := rt.backupHistory.ListBackupHistory(ctx, att.DatabaseName, backupScanLimit, nil)
			if err != nil {
				rt.logger.Warn("api: deploy policy: database backup history", slog.String("name", svc.Name), slog.Any("error", err))
			}
			res.LastSuccess = newestSuccess(rt.currentDatabaseBackups(ctx, att.DatabaseName, rows))
		}
		st.Resources = append(st.Resources, res)
	}
	return st
}

// subjectWithBackup is deployPolicySubject plus the backup and package license state.
func (rt *Router) subjectWithBackup(ctx context.Context, set policy.Set, svc store.DesiredService) policy.Subject {
	subj := deployPolicySubject(svc)
	subj.Backup = rt.backupState(ctx, set, svc)
	subj.Licenses = rt.licenseState(ctx, set, svc)
	return subj
}

// currentDatabaseBackups keeps the rows the live database owns, so a backup of
// an earlier database with the same name never satisfies the rule. A lookup
// failure keeps nothing: the rule fails closed.
func (rt *Router) currentDatabaseBackups(ctx context.Context, name string, rows []store.BackupHistory) []store.BackupHistory {
	if rt.databases == nil {
		return rows
	}
	db, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return nil
	}
	out := make([]store.BackupHistory, 0, len(rows))
	for _, h := range rows {
		if db.OwnsBackup(h.InstanceID, h.StartedAt) {
			out = append(out, h)
		}
	}
	return out
}
