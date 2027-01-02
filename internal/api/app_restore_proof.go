package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/recoveryproof"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Restore proof states, worst first when an app rolls its resources up.
const (
	proofFailing = "failing"
	proofNever   = "never"
	proofStale   = "stale"
	proofProven  = "proven"
	proofNone    = "none"
	// proofLocalOnly marks data whose only backup targets are local, which a drill cannot read back.
	proofLocalOnly = "not_applicable"
)

type restoreProofResource struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	State          string `json:"state"`
	LastPassedAt   string `json:"last_passed_at,omitempty"`
	LastDrillAt    string `json:"last_drill_at,omitempty"`
	LastDrillState string `json:"last_drill_status,omitempty"`
	LatestBackupID string `json:"latest_backup_id,omitempty"`
	// RPOSeconds is the age of the newest succeeded backup, the data a restore would lose.
	RPOSeconds int64 `json:"rpo_seconds,omitempty"`
	// LatestBackupEmpty means the newest backup held no files, so it is no proof.
	LatestBackupEmpty bool `json:"latest_backup_empty,omitempty"`
	// RecoveryMS is the measured duration of the newest passed restore, absent when none was timed.
	RecoveryMS     int64  `json:"recovery_ms,omitempty"`
	RecoveryAt     string `json:"recovery_at,omitempty"`
	RecoverySource string `json:"recovery_source,omitempty"`
	RecoveryStale  bool   `json:"recovery_stale,omitempty"`
	// DataWindowSeconds is the age of the newest backup proven restorable, absent when none is.
	DataWindowSeconds *int64 `json:"data_window_seconds,omitempty"`
	DataBackupAt      string `json:"data_backup_at,omitempty"`
	DataStale         bool   `json:"data_stale,omitempty"`
}

type restoreProofResponse struct {
	App           string `json:"app"`
	State         string `json:"state"`
	Proven        int    `json:"proven"`
	Total         int    `json:"total"`
	LastProvenAt  string `json:"last_proven_at,omitempty"`
	IntervalHours int    `json:"interval_hours"`
	// RPOSeconds is the worst (largest) resource RPO of the app.
	RPOSeconds int64 `json:"rpo_seconds,omitempty"`
	// LocalOnly is true when every resource has only local backup targets, so the state is none, not never.
	LocalOnly bool `json:"local_only,omitempty"`
	// RecoveryMS is set only when every resource has a timed restore; RecoveryBasis says whether it was added up.
	RecoveryMS    int64  `json:"recovery_ms,omitempty"`
	RecoveryBasis string `json:"recovery_basis,omitempty"`
	// DataWindowSeconds is the widest resource window, absent unless every resource has one.
	DataWindowSeconds *int64                 `json:"data_window_seconds,omitempty"`
	Resources         []restoreProofResource `json:"resources"`
}

// proofRank orders states so the roll up is the worst resource.
func proofRank(state string) int {
	// ref: aa7c8b6dbb77
	switch state {
	case proofFailing:
		return 0
	case proofNever:
		return 1
	case proofStale:
		return 2
	}
	return 3
}

func parseProofTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// resourceProofState judges one resource from its health row. A missing row
// (never backed up) has nothing to drill, so it is never proven.
func resourceProofState(h *backup.ResourceHealth, now time.Time, interval time.Duration) restoreProofResource {
	var out restoreProofResource
	if h == nil {
		out.State = proofNever
		return out
	}
	if h.LastBackup != nil {
		out.LatestBackupID = h.LastBackup.ID
		out.LatestBackupEmpty = h.LastBackup.Empty
		if d, ok := backup.RPO(*h, now); ok && d > 0 {
			out.RPOSeconds = int64(d / time.Second)
		}
	}
	var passed time.Time
	if h.LastVerifiedRestore != nil {
		out.LastPassedAt = h.LastVerifiedRestore.At
		passed = parseProofTime(h.LastVerifiedRestore.At)
	}
	if h.LastDrill != nil {
		out.LastDrillAt, out.LastDrillState = h.LastDrill.At, h.LastDrill.Status
	}
	failedSince := h.LastDrill != nil && h.LastDrill.Status == store.DrillStatusFailed &&
		parseProofTime(h.LastDrill.At).After(passed)
	switch {
	case failedSince:
		out.State = proofFailing
	case passed.IsZero() || out.LatestBackupEmpty:
		out.State = proofNever
	case now.Sub(passed) > interval:
		out.State = proofStale
	default:
		out.State = proofProven
	}
	return out
}

// appRestoreProof lists the app's data (owned writable volumes and the attached
// database) with the proof state of each, read from the backup health rows.
func (rt *Router) appRestoreProof(ctx context.Context, svc store.DesiredService, now time.Time, interval time.Duration) ([]restoreProofResource, error) {
	var rows []backup.ResourceHealth
	if rt.backupProtection != nil {
		var err error
		if rows, err = rt.backupProtection.Health(ctx); err != nil {
			return nil, err
		}
	}
	return appRestoreProofFromRows(rows, rt.localBackupTargetIDs(ctx), svc, now, interval), nil
}

// appRestoreProofFromRows lets a caller that judges many apps read the health rows once.
func appRestoreProofFromRows(rows []backup.ResourceHealth, local map[string]bool, svc store.DesiredService, now time.Time, interval time.Duration) []restoreProofResource {
	find := func(kind, app, name string) *backup.ResourceHealth {
		for i := range rows {
			h := &rows[i]
			if h.Kind == kind && h.ResourceName == name && h.AppName == app {
				return h
			}
		}
		return nil
	}
	mark := func(r *restoreProofResource, onlyLocal bool) {
		if onlyLocal && r.State != proofProven {
			r.State = proofLocalOnly
		}
	}
	var out []restoreProofResource
	for _, v := range svc.Volumes {
		logical, owned := ownedVolume(svc, v)
		if v.ReadOnly || !owned {
			continue
		}
		r := resourceProofState(find(store.BackupResourceKindVolume, svc.Name, logical), now, interval)
		r.Kind, r.Name = store.BackupResourceKindVolume, logical
		mark(&r, onlyLocalTargets(rows, local, store.BackupResourceKindVolume, svc.Name, logical))
		out = append(out, r)
	}
	if att := svc.DatabaseAttachment; att != nil && att.DatabaseName != "" {
		r := resourceProofState(find(store.BackupResourceKindDatabase, "", att.DatabaseName), now, interval)
		r.Kind, r.Name = store.BackupResourceKindDatabase, att.DatabaseName
		mark(&r, onlyLocalTargets(rows, local, store.BackupResourceKindDatabase, "", att.DatabaseName))
		out = append(out, r)
	}
	return out
}

// onlyLocalTargets is true when the resource has backup rows and every one targets a local or agent target.
func onlyLocalTargets(rows []backup.ResourceHealth, local map[string]bool, kind, app, name string) bool {
	seen := false
	for i := range rows {
		h := &rows[i]
		if h.Kind != kind || h.ResourceName != name || h.AppName != app {
			continue
		}
		if !local[h.TargetID] {
			return false
		}
		seen = true
	}
	return seen
}

func rollUpRestoreProof(app string, res []restoreProofResource, intervalHours int) restoreProofResponse {
	out := restoreProofResponse{App: app, State: proofNone, Total: len(res), IntervalHours: intervalHours, Resources: res}
	if out.Resources == nil {
		out.Resources = []restoreProofResource{}
	}
	if len(res) == 0 {
		return out
	}
	out.State = proofProven
	var oldest time.Time
	counted := 0
	for _, r := range res {
		if r.State == proofLocalOnly {
			continue
		}
		counted++
		if r.RPOSeconds > out.RPOSeconds {
			out.RPOSeconds = r.RPOSeconds
		}
		if proofRank(r.State) < proofRank(out.State) {
			out.State = r.State
		}
		if r.State != proofProven && r.State != proofStale {
			continue
		}
		if r.State == proofProven {
			out.Proven++
		}
		if t := parseProofTime(r.LastPassedAt); oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
	}
	if counted == 0 {
		out.State, out.LocalOnly, out.Total = proofNone, true, 0
		return out
	}
	out.Total = counted
	if out.Proven == out.Total {
		out.LastProvenAt = oldest.UTC().Format(time.RFC3339)
	}
	return out
}

// handleAppRestoreProof handles GET /api/v1/apps/{name}/restore-proof.
func (rt *Router) handleAppRestoreProof(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: restore proof: load app failed", err, slog.String("name", name))
		return
	}
	hours := rt.globalDrillHours(r.Context())
	res, err := rt.appRestoreProof(r.Context(), *svc, time.Now(), time.Duration(hours)*time.Hour)
	if err != nil {
		rt.internalError(w, "api: restore proof: health failed", err, slog.String("name", name))
		return
	}
	out := rollUpRestoreProof(name, res, hours)
	if err := rt.addRecoveryTimes(r.Context(), name, &out, time.Now()); err != nil {
		rt.internalError(w, "api: restore proof: recovery records failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// recoveryRecordLimit bounds the newest backups, drills and restores read per resource.
const recoveryRecordLimit = 200

// addRecoveryTimes fills the measured recovery time and data window. It leaves states and roll up alone.
func (rt *Router) addRecoveryTimes(ctx context.Context, app string, out *restoreProofResponse, now time.Time) error {
	if len(out.Resources) == 0 {
		return nil
	}
	th, err := recoveryproof.ThresholdsFrom(os.LookupEnv)
	if err != nil {
		rt.logger.Warn("api: restore proof: bad threshold, using defaults", slog.Any("error", err))
		th = recoveryproof.DefaultThresholds()
	}
	var rec recoveryproof.Records
	components := make([]recoveryproof.Resource, 0, len(out.Resources))
	for _, r := range out.Resources {
		c := recoveryproof.Resource{Kind: r.Kind, Name: r.Name}
		if r.Kind == store.BackupResourceKindVolume {
			c.App = app
			err = rt.volumeRecoveryRecords(ctx, app, r.Name, &rec)
		} else {
			c.Since, err = rt.databaseRecoveryRecords(ctx, r.Name, &rec)
		}
		if err != nil {
			return fmt.Errorf("recovery records of %s %q: %w", r.Kind, r.Name, err)
		}
		components = append(components, c)
	}
	applyAppProof(out, recoveryproof.EvaluateApp(app, components, rec, th, now))
	return nil
}

func applyAppProof(out *restoreProofResponse, p recoveryproof.AppProof) {
	for i, c := range p.Components {
		r := &out.Resources[i]
		if c.Recovery != nil {
			r.RecoveryMS = c.Recovery.Duration.Milliseconds()
			r.RecoveryAt = c.Recovery.At.UTC().Format(time.RFC3339)
			r.RecoverySource, r.RecoveryStale = string(c.Recovery.Source), c.RecoveryStale
		}
		if c.Data != nil {
			secs := int64(c.Data.Window / time.Second)
			r.DataWindowSeconds, r.DataStale = &secs, c.DataStale
			r.DataBackupAt = c.Data.BackupAt.UTC().Format(time.RFC3339)
		}
	}
	if p.RecoveryDuration != nil {
		out.RecoveryMS, out.RecoveryBasis = p.RecoveryDuration.Milliseconds(), p.RecoveryBasis
	}
	if p.DataWindow != nil {
		secs := int64(*p.DataWindow / time.Second)
		out.DataWindowSeconds = &secs
	}
}

// volumeRecoveryRecords keeps only evidence tied to a backup of this app instance,
// so a recreated app does not inherit proof from an earlier one with the same name.
func (rt *Router) volumeRecoveryRecords(ctx context.Context, app, volume string, rec *recoveryproof.Records) error {
	if rt.serviceVolumeBackupHistory == nil {
		return nil
	}
	backups, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, app, volume, recoveryRecordLimit, nil)
	if err != nil {
		return err
	}
	rec.Backups = append(rec.Backups, backups...)
	mine := make(map[string]bool, len(backups))
	for _, b := range backups {
		mine[b.ID] = true
	}
	if rt.backupProtectionStore != nil {
		drills, err := rt.backupProtectionStore.ListBackupDrills(ctx, app, volume, "", recoveryRecordLimit)
		if err != nil {
			return err
		}
		for _, d := range drills {
			if mine[d.BackupHistoryID] {
				rec.Drills = append(rec.Drills, d)
			}
		}
	}
	src, ok := rt.restoreHistory.(VolumeRestoreVerificationStore)
	if !ok || rt.serviceVolumeRestoreHistory == nil {
		return nil
	}
	restores, err := rt.serviceVolumeRestoreHistory.ListServiceVolumeRestoreHistory(ctx, app, volume)
	if err != nil {
		return err
	}
	for _, h := range restores[:min(len(restores), recoveryRecordLimit)] {
		if !mine[h.BackupHistoryID] {
			continue
		}
		v, err := src.GetVolumeRestoreVerification(ctx, app, volume, h.ID)
		if errors.Is(err, store.ErrRestoreVerificationNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		rec.Restores = append(rec.Restores, h)
		rec.Verifications = append(rec.Verifications, v)
	}
	return nil
}

// databaseRecoveryRecords returns when this database was created, so older evidence under its name is dropped.
func (rt *Router) databaseRecoveryRecords(ctx context.Context, name string, rec *recoveryproof.Records) (time.Time, error) {
	var since time.Time
	if rt.databases != nil {
		db, err := rt.databases.GetDesiredDatabase(ctx, name)
		if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			return since, err
		}
		if err == nil {
			since = parseProofTime(db.CreatedAt)
		}
	}
	if rt.backupHistory != nil {
		backups, err := rt.backupHistory.ListBackupHistory(ctx, name, recoveryRecordLimit, nil)
		if err != nil {
			return since, err
		}
		rec.Backups = append(rec.Backups, backups...)
	}
	if rt.backupProtectionStore != nil {
		drills, err := rt.backupProtectionStore.ListBackupDrills(ctx, "", "", name, recoveryRecordLimit)
		if err != nil {
			return since, err
		}
		rec.Drills = append(rec.Drills, drills...)
	}
	src, ok := rt.restoreHistory.(RestoreVerificationStore)
	if !ok {
		return since, nil
	}
	restores, err := rt.restoreHistory.ListRestoreHistory(ctx, name)
	if err != nil {
		return since, err
	}
	for _, h := range restores[:min(len(restores), recoveryRecordLimit)] {
		v, err := src.GetRestoreVerification(ctx, name, h.ID)
		if errors.Is(err, store.ErrRestoreVerificationNotFound) {
			continue
		}
		if err != nil {
			return since, err
		}
		rec.Restores = append(rec.Restores, h)
		rec.Verifications = append(rec.Verifications, v)
	}
	return since, nil
}

func provenRestoreRuleOn(set policy.Set) bool {
	r, ok := set[policy.RuleProvenRestore]
	return ok && (r.Mode == policy.ModeWarn || r.Mode == policy.ModeEnforce)
}

// provenRestoreState fills the proof side of the backup state for the
// require_proven_restore rule. A health read error leaves every resource
// unproven, so the rule fails closed.
func (rt *Router) provenRestoreState(ctx context.Context, st *policy.BackupState, svc store.DesiredService) {
	st.ProofWindowHours = 168
	if rs := rt.RuntimeSettings(); rs != nil {
		if h := rs.Int(ctx, runtimesettings.KeyPolicyProvenRestoreWindowHours); h > 0 {
			st.ProofWindowHours = float64(h)
		}
	}
	res, err := rt.appRestoreProof(ctx, svc, st.Now, 0)
	if err != nil {
		rt.logger.Warn("api: deploy policy: restore proof", slog.String("name", svc.Name), slog.Any("error", err))
	}
	for _, r := range res {
		pr := policy.BackupResource{Name: r.Kind + " " + r.Name}
		if err == nil {
			pr.LastSuccess = parseProofTime(r.LastPassedAt)
		}
		st.Proofs = append(st.Proofs, pr)
	}
}

// localBackupTargetIDs lists targets a drill cannot read back: local paths and node directories.
func (rt *Router) localBackupTargetIDs(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if rt.backupTargets == nil {
		return out
	}
	list, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return out
	}
	for _, t := range list {
		if strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme) || strings.HasPrefix(t.Endpoint, backup.AgentEndpointScheme) {
			out[t.ID] = true
		}
	}
	return out
}
