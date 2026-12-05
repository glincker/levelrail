package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type backupsSummaryResponse struct {
	Total        int    `json:"total"`
	Protected    int    `json:"protected"`
	Unprotected  int    `json:"unprotected"`
	Failing      int    `json:"failing"`
	NeverRan     int    `json:"never_ran"`
	Unverified   int    `json:"unverified"`
	LastSuccess  string `json:"last_success_at,omitempty"`
	LastFailure  string `json:"last_failure_at,omitempty"`
	OldestLatest string `json:"oldest_latest_backup_at,omitempty"`
	// OldestLatestAgeSeconds is the age of the stalest resource's newest backup.
	OldestLatestAgeSeconds int64  `json:"oldest_latest_age_seconds"`
	LastDrillAt            string `json:"last_drill_at,omitempty"`
	LastDrillStatus        string `json:"last_drill_status,omitempty"`
	GeneratedAt            string `json:"generated_at"`
}

// summarizeBackups folds per-resource health into fleet counts and times.
// Scratch resources are left out so previews do not skew protection.
func summarizeBackups(sum backup.CoverageSummary, health []backup.ResourceHealth, now time.Time) backupsSummaryResponse {
	out := backupsSummaryResponse{
		Total: sum.Total, Protected: sum.Protected, Unprotected: sum.Unprotected, Failing: sum.Failing,
		NeverRan: sum.NeverRan, Unverified: sum.Unverified, GeneratedAt: now.UTC().Format(time.RFC3339),
	}
	var lastOK, lastFail, lastDrill, oldest time.Time
	for _, h := range health {
		if h.LastBackup != nil {
			if t, ok := parseSummaryTime(h.LastBackup.At); ok {
				lastOK = laterTime(lastOK, t)
				if oldest.IsZero() || t.Before(oldest) {
					oldest = t
				}
			}
		}
		if h.LastFinished != nil && h.LastFinished.Status == store.BackupStatusFailed {
			if t, ok := parseSummaryTime(h.LastFinished.At); ok {
				lastFail = laterTime(lastFail, t)
			}
		}
		if h.LastDrill != nil {
			if t, ok := parseSummaryTime(h.LastDrill.At); ok && t.After(lastDrill) {
				lastDrill = t
				out.LastDrillStatus = h.LastDrill.Status
			}
		}
	}
	out.LastSuccess, out.LastFailure, out.LastDrillAt = fmtSummaryTime(lastOK), fmtSummaryTime(lastFail), fmtSummaryTime(lastDrill)
	if !oldest.IsZero() {
		out.OldestLatest = fmtSummaryTime(oldest)
		out.OldestLatestAgeSeconds = int64(now.Sub(oldest).Seconds())
	}
	return out
}

func parseSummaryTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

func laterTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func fmtSummaryTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// handleBackupsSummary handles GET /api/v1/backups/summary: protection counts
// and the newest and stalest backup times, for fleet dashboard widgets.
func (rt *Router) handleBackupsSummary(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup coverage is not configured on this control plane")
		return
	}
	key, err := rt.summaryScopeKey(r, "backups")
	if err != nil {
		rt.internalError(w, "api: backups summary: resolve caller failed", err)
		return
	}
	v, err := rt.cachedSummary(r.Context(), key, func(ctx context.Context) (any, error) {
		health, err := rt.backupProtection.Health(ctx)
		if err != nil {
			return nil, err
		}
		res, err := rt.coverageResources(ctx, health)
		if err != nil {
			return nil, err
		}
		_, sum := backup.DeriveCoverage(res, health)
		return summarizeBackups(sum, health, time.Now()), nil
	})
	if err != nil {
		rt.internalError(w, "api: backups summary failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
