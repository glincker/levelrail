package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func rehearsalRuleOn(set policy.Set) bool {
	// ref: fdb78fdd8ec8
	r, ok := set[policy.RuleRequireRehearsal]
	return ok && (r.Mode == policy.ModeWarn || r.Mode == policy.ModeEnforce)
}

// rehearsalState lists the app's linked managed databases with their newest
// rehearsal. Anything it cannot read is reported as unknown, so the rule fails closed.
func (rt *Router) rehearsalState(ctx context.Context, svc store.DesiredService, now time.Time) *policy.RehearsalState {
	st := &policy.RehearsalState{Now: now, WindowHours: 168}
	if rs := rt.RuntimeSettings(); rs != nil {
		if h := rs.Int(ctx, runtimesettings.KeyPolicyRehearsalWindowHours); h > 0 {
			st.WindowHours = float64(h)
		}
	}
	names := map[string]bool{}
	for _, ref := range databaseEnvRefs(&svc) {
		names[ref.Database] = true
	}
	if len(names) == 0 {
		return st
	}
	if rt.databases == nil || rt.backupProtectionStore == nil || rt.backupHistory == nil {
		st.Unknown = "restore drills are not available on this control plane"
		return st
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		db, err := rt.databases.GetDesiredDatabase(ctx, name)
		if err != nil {
			rt.logger.Warn("api: deploy policy: rehearsal database", slog.String("name", name), slog.Any("error", err))
			st.Unknown = "database " + name + " could not be read"
			return st
		}
		if !schemaBranchEngine(db.Engine) && db.Engine != store.EngineMongoDB {
			continue
		}
		passed, err := rt.lastRehearsal(ctx, *db)
		if err != nil {
			rt.logger.Warn("api: deploy policy: rehearsal drills", slog.String("name", name), slog.Any("error", err))
			st.Unknown = "the restore drills of database " + name + " could not be read"
			return st
		}
		st.Databases = append(st.Databases, policy.BackupResource{Name: name, LastSuccess: passed})
	}
	return st
}

// lastRehearsal is when the newest finished drill of this database instance restored it, or zero
// when that drill did not. A drill of an earlier database with the same name never counts.
func (rt *Router) lastRehearsal(ctx context.Context, db store.DesiredDatabase) (time.Time, error) {
	drills, err := rt.backupProtectionStore.ListBackupDrills(ctx, "", "", db.Name, rehearsalBackupScan)
	if err != nil {
		return time.Time{}, err
	}
	for _, d := range drills {
		if d.DatabaseName != db.Name || d.ResourceKind == store.BackupResourceKindVolume ||
			d.Status == store.DrillStatusRunning || d.Status == store.DrillStatusCanceled {
			continue
		}
		h, err := rt.backupHistory.GetBackupHistory(ctx, d.BackupHistoryID)
		if errors.Is(err, store.ErrBackupHistoryNotFound) {
			continue
		}
		if err != nil {
			return time.Time{}, err
		}
		if h.DatabaseName != db.Name || !db.OwnsBackup(h.InstanceID, h.StartedAt) {
			continue
		}
		if d.Status != store.DrillStatusPassed || !d.RestoreOK {
			return time.Time{}, nil
		}
		return parseProofTime(d.FinishedAt), nil
	}
	return time.Time{}, nil
}
