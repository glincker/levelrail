package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Readiness verdicts. Only ready is green: anything unproven is unknown.
const (
	readinessReady    = "ready"
	readinessUnknown  = "unknown"
	readinessAtRisk   = "at_risk"
	readinessNotReady = "not_ready"
)

// Where the newest recoverable copy lives, relative to the server that holds the data.
const (
	offBoxPrimary = "primary"
	offBoxCopied  = "copied"
	offBoxPending = "pending"
	offBoxFailed  = "failed"
	offBoxNone    = "none"
	offBoxUnknown = "unknown"
)

const (
	defaultReadinessBackupAgeHours = 30
	defaultReadinessVerifyAgeHours = 336
	defaultReadinessCopyLagHours   = 6
	defaultReadinessRunningHours   = 6
	readinessCopyScanLimit         = 5000
)

type readinessThresholds struct {
	MaxBackupAgeHours int `json:"max_backup_age_hours"`
	MaxVerifyAgeHours int `json:"max_verify_age_hours"`
	MaxCopyLagHours   int `json:"max_copy_lag_hours"`
	MaxRunningHours   int `json:"max_running_hours"`
}

type readinessReason struct {
	Code    string `json:"code"`
	Verdict string `json:"verdict"`
	Text    string `json:"text"`
}

type readinessRow struct {
	Kind    string            `json:"kind"`
	AppName string            `json:"app_name,omitempty"`
	Name    string            `json:"name"`
	Verdict string            `json:"verdict"`
	Reasons []readinessReason `json:"reasons"`
	// LossWindowSeconds is the data lost if this server died now; absent when no copy is known to survive that.
	LossWindowSeconds *int64 `json:"loss_window_seconds,omitempty"`
	// LocalLossWindowSeconds is the age of the newest backup wherever it is stored.
	LocalLossWindowSeconds *int64 `json:"local_loss_window_seconds,omitempty"`
	LatestBackupAt         string `json:"latest_backup_at,omitempty"`
	OffBoxBackupAt         string `json:"off_box_backup_at,omitempty"`
	LastVerifiedAt         string `json:"last_verified_at,omitempty"`
	OffBox                 string `json:"off_box"`
	CopyLagSeconds         *int64 `json:"copy_lag_seconds,omitempty"`
	// latestBackupID is what a restore drill would run against; the protect plan reads it.
	latestBackupID string
}

type readinessSummary struct {
	Total    int `json:"total"`
	Ready    int `json:"ready"`
	AtRisk   int `json:"at_risk"`
	NotReady int `json:"not_ready"`
	Unknown  int `json:"unknown"`
	// WorstLossWindowSeconds covers only resources that have a window; WithoutLossWindow counts the rest.
	WorstLossWindowSeconds *int64 `json:"worst_loss_window_seconds,omitempty"`
	WithoutLossWindow      int    `json:"without_loss_window"`
}

type backupReadinessResponse struct {
	Verdict     string              `json:"verdict"`
	GeneratedAt string              `json:"generated_at"`
	Thresholds  readinessThresholds `json:"thresholds"`
	Summary     readinessSummary    `json:"summary"`
	Resources   []readinessRow      `json:"resources"`
}

// readinessTarget is what is known about where a backup target stores bytes.
type readinessTarget struct {
	known    bool
	endpoint string
	// remote is true only when a network endpoint was proven to be off this install.
	remote bool
}

type readinessInput struct {
	row      backup.CoverageRow
	health   *backup.ResourceHealth
	target   readinessTarget
	settings store.BackupCopySettings
	// copies holds this resource's copies to other targets, newest backup first.
	copies  []store.BackupCopy
	targets map[string]readinessTarget
	// keyUnconfirmed is true for sealed backups whose private key was never confirmed stored elsewhere.
	keyUnconfirmed bool
}

func verdictRank(v string) int {
	// ref: 5d224d9ae0d6
	switch v {
	case readinessNotReady:
		return 3
	case readinessAtRisk:
		return 2
	case readinessUnknown:
		return 1
	}
	return 0
}

func (r *readinessRow) add(verdict, code, text string) {
	r.Reasons = append(r.Reasons, readinessReason{Code: code, Verdict: verdict, Text: text})
	if verdictRank(verdict) > verdictRank(r.Verdict) {
		r.Verdict = verdict
	}
}

func ageSeconds(now, at time.Time) *int64 {
	s := int64(now.Sub(at).Seconds())
	if s < 0 {
		s = 0
	}
	return &s
}

func hoursText(n int) string { return fmt.Sprintf("%d hours", n) }

// assessReadiness joins one resource's coverage, restore proof and off-box copy into a verdict.
func assessReadiness(in readinessInput, th readinessThresholds, now time.Time) readinessRow {
	row := readinessRow{Kind: in.row.Kind, AppName: in.row.AppName, Name: in.row.Name, Verdict: readinessReady, Reasons: []readinessReason{}, OffBox: offBoxUnknown}
	h := in.health
	scheduled := in.row.State != backup.CoverageUnprotected
	if h == nil || h.LastBackup == nil {
		row.OffBox = offBoxNone
		row.add(readinessNotReady, "no_backup", "there is no successful backup to restore from")
		if !scheduled {
			row.add(readinessNotReady, "no_schedule", "no backup schedule")
		} else if h != nil && h.LastFinished != nil && h.LastFinished.Status == store.BackupStatusFailed {
			row.add(readinessNotReady, "attempt_failed", "the latest backup attempt failed")
		}
		if h != nil {
			assessRunning(&row, h, th, now)
		}
		return row
	}
	if !scheduled {
		row.add(readinessAtRisk, "no_schedule", "no backup schedule, nothing keeps the backup current")
	}
	if h.LastFinished != nil && h.LastFinished.Status == store.BackupStatusFailed && h.LastFinished.At > h.LastBackup.At {
		row.add(readinessAtRisk, "attempt_failed", "the latest backup attempt failed")
	}
	assessRunning(&row, h, th, now)

	row.LatestBackupAt, row.latestBackupID = h.LastBackup.At, h.LastBackup.ID
	latest, latestErr := time.Parse(time.RFC3339, h.LastBackup.At)
	if latestErr != nil {
		row.add(readinessUnknown, "backup_time_unknown", "the time of the latest backup cannot be read")
	} else {
		row.LocalLossWindowSeconds = ageSeconds(now, latest)
		if now.Sub(latest) > time.Duration(th.MaxBackupAgeHours)*time.Hour {
			row.add(readinessAtRisk, "backup_stale", "the latest backup is older than "+hoursText(th.MaxBackupAgeHours))
		}
	}

	assessRestoreProof(&row, in, th, now)
	assessOffBox(&row, in, th, now, latest, latestErr == nil)
	if in.keyUnconfirmed {
		row.add(readinessUnknown, "key_unconfirmed", "the backup is encrypted and nobody has confirmed the private key is stored off this server")
	}
	return row
}

// assessRunning flags a backup marked running for so long that its outcome cannot be trusted.
func assessRunning(row *readinessRow, h *backup.ResourceHealth, th readinessThresholds, now time.Time) {
	a := h.LastAttempt
	if a == nil || a.Status != store.BackupStatusRunning {
		return
	}
	at, err := time.Parse(time.RFC3339, a.At)
	if err != nil || now.Sub(at) > time.Duration(th.MaxRunningHours)*time.Hour {
		row.add(readinessUnknown, "attempt_stuck", "a backup has been marked running for more than "+hoursText(th.MaxRunningHours)+", its outcome is unknown")
	}
}

func assessRestoreProof(row *readinessRow, in readinessInput, th readinessThresholds, now time.Time) {
	h := in.health
	if h.LastVerifiedRestore != nil {
		row.LastVerifiedAt = h.LastVerifiedRestore.At
	}
	if h.LastDrill != nil && h.LastDrill.Status == store.DrillStatusFailed {
		row.add(readinessNotReady, "drill_failed", "the last restore drill failed")
		return
	}
	if h.LastVerifiedRestore == nil {
		if in.target.known && !drillable(in.target.endpoint) {
			row.add(readinessUnknown, "drill_unsupported", "restore drills cannot run on this backup target, so no restore is proven")
			return
		}
		row.add(readinessUnknown, "never_verified", "no restore has been proven to work yet")
		return
	}
	at, err := time.Parse(time.RFC3339, h.LastVerifiedRestore.At)
	if err != nil {
		row.add(readinessUnknown, "verify_time_unknown", "the time of the last verified restore cannot be read")
		return
	}
	if now.Sub(at) > time.Duration(th.MaxVerifyAgeHours)*time.Hour {
		row.add(readinessAtRisk, "verify_stale", "the last verified restore is older than "+hoursText(th.MaxVerifyAgeHours))
	}
}

func drillable(endpoint string) bool {
	return !strings.HasPrefix(endpoint, store.LocalEndpointScheme) && !strings.HasPrefix(endpoint, backup.AgentEndpointScheme)
}

// endpointPlacement says whether bytes on a target survive the loss of this server.
// A node directory is unknown: it may be the very node that holds the data.
func endpointPlacement(t readinessTarget) string {
	switch {
	case !t.known, strings.HasPrefix(t.endpoint, backup.AgentEndpointScheme):
		return offBoxUnknown
	case strings.HasPrefix(t.endpoint, store.LocalEndpointScheme):
		return offBoxNone
	case !t.remote:
		return offBoxUnknown
	}
	return offBoxPrimary
}

func assessOffBox(row *readinessRow, in readinessInput, th readinessThresholds, now, latest time.Time, latestKnown bool) {
	primary := endpointPlacement(in.target)
	copying := in.settings.Enabled && in.settings.TargetID != "" && in.settings.TargetID != in.health.TargetID
	maxLag := time.Duration(th.MaxCopyLagHours) * time.Hour

	// A second copy only counts when its destination is known to be off this server.
	var newestCopied *store.BackupCopy
	var current *store.BackupCopy
	for i := range in.copies {
		c := &in.copies[i]
		if c.BackupHistoryID == in.health.LastBackup.ID && c.TargetID == in.settings.TargetID {
			current = c
		}
		if newestCopied == nil && c.Status == store.BackupCopySucceeded && endpointPlacement(in.targets[c.TargetID]) == offBoxPrimary {
			newestCopied = c
		}
	}

	if copying && latestKnown {
		assessCopyLag(row, in.settings, current, latest, now, maxLag, primary)
	}

	if primary == offBoxPrimary {
		row.OffBox = offBoxPrimary
		if latestKnown {
			row.OffBoxBackupAt, row.LossWindowSeconds = row.LatestBackupAt, ageSeconds(now, latest)
		}
		return
	}
	if newestCopied != nil {
		at, err := time.Parse(time.RFC3339, newestCopied.BackupFinished)
		if err == nil {
			row.OffBoxBackupAt, row.LossWindowSeconds = newestCopied.BackupFinished, ageSeconds(now, at)
			row.OffBox = offBoxCopied
			if newestCopied.BackupHistoryID != in.health.LastBackup.ID {
				row.OffBox = offBoxPending
				if current != nil && current.Status == store.BackupCopyFailed {
					row.OffBox = offBoxFailed
				}
			}
			if now.Sub(at) > time.Duration(th.MaxBackupAgeHours)*time.Hour {
				row.add(readinessAtRisk, "off_box_stale", "the newest copy off this server is older than "+hoursText(th.MaxBackupAgeHours))
			}
			return
		}
	}
	if primary == offBoxUnknown {
		row.OffBox = offBoxUnknown
		row.add(readinessUnknown, "off_box_unknown", "it cannot be confirmed that any backup is stored away from this server")
		return
	}
	row.OffBox = offBoxNone
	if current != nil && current.Status == store.BackupCopyFailed {
		row.OffBox = offBoxFailed
	} else if copying && current != nil {
		row.OffBox = offBoxPending
	}
	row.add(readinessAtRisk, "no_off_box", "no backup is stored away from this server, losing the server loses the data")
}

func assessCopyLag(row *readinessRow, s store.BackupCopySettings, current *store.BackupCopy, latest, now time.Time, maxLag time.Duration, primary string) {
	if current != nil {
		finished, err := time.Parse(time.RFC3339, current.BackupFinished)
		if err == nil {
			latest = finished
		}
		switch current.Status {
		case store.BackupCopySucceeded:
			if copied, err := time.Parse(time.RFC3339, current.CopiedAt); err == nil {
				row.CopyLagSeconds = ageSeconds(copied, latest)
			}
			return
		case store.BackupCopyFailed:
			row.CopyLagSeconds = ageSeconds(now, latest)
			row.add(readinessAtRisk, "copy_failed", "the second copy of the latest backup failed")
			return
		}
	} else if enabled, err := time.Parse(time.RFC3339, s.EnabledAt); err == nil && latest.Before(enabled) {
		// Backups older than the copy setting are never queued; a remote primary has nothing overdue.
		if primary == offBoxPrimary {
			return
		}
	}
	row.CopyLagSeconds = ageSeconds(now, latest)
	if now.Sub(latest) > maxLag {
		row.add(readinessAtRisk, "copy_lagging", "the second copy of the latest backup is more than "+hoursText(int(maxLag/time.Hour))+" behind")
	}
}

func summarizeReadiness(rows []readinessRow) (string, readinessSummary) {
	sum := readinessSummary{Total: len(rows)}
	verdict := readinessReady
	if len(rows) == 0 {
		verdict = readinessUnknown
	}
	for _, r := range rows {
		switch r.Verdict {
		case readinessReady:
			sum.Ready++
		case readinessAtRisk:
			sum.AtRisk++
		case readinessNotReady:
			sum.NotReady++
		default:
			sum.Unknown++
		}
		if verdictRank(r.Verdict) > verdictRank(verdict) {
			verdict = r.Verdict
		}
		switch w := r.LossWindowSeconds; {
		case w == nil:
			sum.WithoutLossWindow++
		case sum.WorstLossWindowSeconds == nil || *w > *sum.WorstLossWindowSeconds:
			v := *w
			sum.WorstLossWindowSeconds = &v
		}
	}
	return verdict, sum
}

func (rt *Router) readinessThresholds(ctx context.Context) readinessThresholds {
	return readinessThresholds{
		MaxBackupAgeHours: rt.tunableInt(ctx, runtimesettings.KeyBackupsReadinessBackupAgeHours, "APP_BACKUP_READINESS_MAX_BACKUP_AGE_HOURS", defaultReadinessBackupAgeHours),
		MaxVerifyAgeHours: rt.tunableInt(ctx, runtimesettings.KeyBackupsReadinessVerifyAgeHours, "APP_BACKUP_READINESS_MAX_VERIFY_AGE_HOURS", defaultReadinessVerifyAgeHours),
		MaxCopyLagHours:   rt.tunableInt(ctx, runtimesettings.KeyBackupsReadinessCopyLagHours, "APP_BACKUP_READINESS_MAX_COPY_LAG_HOURS", defaultReadinessCopyLagHours),
		MaxRunningHours:   rt.tunableInt(ctx, runtimesettings.KeyBackupsReadinessRunningHours, "APP_BACKUP_READINESS_MAX_RUNNING_HOURS", defaultReadinessRunningHours),
	}
}

// visibleCoverage returns the non-scratch coverage rows the caller may read, with their health.
func (rt *Router) visibleCoverage(r *http.Request) ([]backup.CoverageRow, map[[3]string]*backup.ResourceHealth, error) {
	ctx := r.Context()
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, nil, fmt.Errorf("app visibility: %w", err)
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, nil, fmt.Errorf("database visibility: %w", err)
	}
	health, err := rt.backupProtection.Health(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("backup health: %w", err)
	}
	res, err := rt.coverageResources(ctx, health)
	if err != nil {
		return nil, nil, err
	}
	rows, _ := backup.DeriveCoverage(res, health)
	out := rows[:0]
	for _, c := range rows {
		visible := false
		if c.Kind == store.BackupResourceKindDatabase {
			visible = canSeeDB(c.Name)
		} else {
			visible = canSeeApp(c.AppName)
		}
		if visible && !c.Scratch {
			out = append(out, c)
		}
	}
	byKey := make(map[[3]string]*backup.ResourceHealth, len(health))
	for i := range health {
		h := &health[i]
		byKey[[3]string{h.Kind, h.AppName, h.ResourceName}] = h
	}
	return out, byKey, nil
}

// copyState reads the second-destination setting and copies grouped by resource label.
func (rt *Router) copyState(ctx context.Context) (store.BackupCopySettings, map[[2]string][]store.BackupCopy, error) {
	byResource := map[[2]string][]store.BackupCopy{}
	st, ok := rt.backupTargets.(backupCopyStore)
	if !ok {
		return store.BackupCopySettings{}, byResource, nil
	}
	settings, err := st.GetBackupCopySettings(ctx)
	if err != nil {
		return settings, nil, fmt.Errorf("get backup copy settings: %w", err)
	}
	copies, err := st.ListBackupCopies(ctx, readinessCopyScanLimit)
	if err != nil {
		return settings, nil, fmt.Errorf("list backup copies: %w", err)
	}
	for _, c := range copies {
		k := [2]string{c.ResourceKind, c.ResourceName}
		byResource[k] = append(byResource[k], c)
	}
	return settings, byResource, nil
}

func (rt *Router) buildReadiness(r *http.Request) (backupReadinessResponse, error) {
	ctx := r.Context()
	rows, health, err := rt.visibleCoverage(r)
	if err != nil {
		return backupReadinessResponse{}, err
	}
	settings, copies, err := rt.copyState(ctx)
	if err != nil {
		return backupReadinessResponse{}, err
	}
	list, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return backupReadinessResponse{}, fmt.Errorf("list backup targets: %w", err)
	}
	targets := rt.readinessTargets(ctx, list)
	enc := rt.encryptionResource(ctx)

	now := time.Now().UTC()
	th := rt.readinessThresholds(ctx)
	out := make([]readinessRow, 0, len(rows))
	for _, c := range rows {
		h := health[[3]string{c.Kind, c.AppName, c.Name}]
		in := readinessInput{row: c, health: h, settings: settings, targets: targets}
		label := c.Name
		if c.Kind == store.BackupResourceKindVolume {
			label = c.AppName + "/" + c.Name
		}
		for _, cp := range copies[[2]string{c.Kind, label}] {
			if h == nil || !h.Disowned[cp.BackupHistoryID] {
				in.copies = append(in.copies, cp)
			}
		}
		if h != nil {
			cp := *h
			// The newest backup may sit on an older target than the one now scheduled.
			if h.LastBackup != nil {
				cp.TargetID = h.LastBackup.TargetID
			}
			in.health, in.target = &cp, targets[cp.TargetID]
			in.keyUnconfirmed = h.Encrypted && !enc.KeyStoredOffBox
		}
		out = append(out, assessReadiness(in, th, now))
	}
	sort.SliceStable(out, func(i, j int) bool { return verdictRank(out[i].Verdict) > verdictRank(out[j].Verdict) })
	verdict, sum := summarizeReadiness(out)
	return backupReadinessResponse{Verdict: verdict, GeneratedAt: now.Format(time.RFC3339), Thresholds: th, Summary: sum, Resources: out}, nil
}

// handleBackupReadiness handles GET /api/v1/backups/readiness: could each resource be recovered today.
func (rt *Router) handleBackupReadiness(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup coverage is not configured on this control plane")
		return
	}
	res, err := rt.buildReadiness(r)
	if err != nil {
		rt.internalError(w, "api: backup readiness failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
