package api

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type postureRowResource struct {
	Kind             string `json:"kind"`
	AppName          string `json:"app_name,omitempty"`
	Name             string `json:"name"`
	State            string `json:"state"`
	RPOSeconds       *int64 `json:"rpo_seconds,omitempty"`
	RTOSeconds       *int64 `json:"rto_seconds,omitempty"`
	TargetRPOSeconds int64  `json:"target_rpo_seconds,omitempty"`
	TargetRTOSeconds int64  `json:"target_rto_seconds,omitempty"`
	RPOOverTarget    bool   `json:"rpo_over_target,omitempty"`
	RTOOverTarget    bool   `json:"rto_over_target,omitempty"`
}

type postureSummaryResource struct {
	Total           int    `json:"total"`
	OK              int    `json:"ok"`
	OverTarget      int    `json:"over_target"`
	NoData          int    `json:"no_data"`
	Unprotected     int    `json:"unprotected"`
	WorstRPOSeconds *int64 `json:"worst_rpo_seconds,omitempty"`
	WorstRTOSeconds *int64 `json:"worst_rto_seconds,omitempty"`
}

type backupPostureResponse struct {
	GeneratedAt string                 `json:"generated_at"`
	Summary     postureSummaryResource `json:"summary"`
	// RestoreBytesPerSecond is the speed measured by passed drills, 0 when none ran.
	RestoreBytesPerSecond float64              `json:"restore_bytes_per_second"`
	TargetRPOHours        int                  `json:"target_rpo_hours"`
	TargetRTOMinutes      int                  `json:"target_rto_minutes"`
	Resources             []postureRowResource `json:"resources"`
}

// postureTargets reads the live recovery targets: fleet wide numbers plus per resource overrides.
func (rt *Router) postureTargets(ctx context.Context) (backup.PostureTargets, int, int) {
	rpo := rt.tunableInt(ctx, runtimesettings.KeyBackupTargetRPOHours, "APP_BACKUP_TARGET_RPO_HOURS", 0)
	rto := rt.tunableInt(ctx, runtimesettings.KeyBackupTargetRTOMinutes, "APP_BACKUP_TARGET_RTO_MINUTES", 0)
	raw := os.Getenv("APP_BACKUP_RESOURCE_TARGETS")
	if rt.runtimeSettings != nil {
		raw = rt.runtimeSettings.String(ctx, runtimesettings.KeyBackupResourceTargets)
	}
	per, err := backup.ParsePostureTargets(raw)
	if err != nil {
		per = nil
	}
	return backup.PostureTargets{
		Default:     backup.PostureTarget{RPO: time.Duration(rpo) * time.Hour, RTO: time.Duration(rto) * time.Minute},
		PerResource: per,
	}, rpo, rto
}

// measuredRestoreThroughput is the restore speed of passed drills in bytes per second, 0 when none ran.
func (rt *Router) measuredRestoreThroughput(ctx context.Context) float64 {
	if rt.backupProtection == nil {
		return 0
	}
	health, err := rt.backupProtection.Health(ctx)
	if err != nil {
		return 0
	}
	drills := make([]backup.DrillSummary, 0, len(health))
	for _, h := range health {
		if h.LastVerifiedRestore != nil {
			drills = append(drills, *h.LastVerifiedRestore)
		}
	}
	return backup.MeasureThroughput(drills)
}

// handleBackupPosture handles GET /api/v1/backups/posture: measured recovery point and time per
// database and app volume, against optional targets.
func (rt *Router) handleBackupPosture(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtection == nil {
		writeError(w, http.StatusNotImplemented, "backup posture is not configured on this control plane")
		return
	}
	rows, _, _, err := rt.callerCoverage(r)
	if err != nil {
		rt.internalError(w, "api: backup posture failed", err)
		return
	}
	targets, rpoHours, rtoMinutes := rt.postureTargets(r.Context())
	now := time.Now().UTC()
	posture, sum := backup.DerivePosture(rows, targets, now)
	resp := backupPostureResponse{
		GeneratedAt:           now.Format(time.RFC3339),
		RestoreBytesPerSecond: rt.measuredRestoreThroughput(r.Context()),
		TargetRPOHours:        rpoHours,
		TargetRTOMinutes:      rtoMinutes,
		Summary: postureSummaryResource{
			Total: sum.Total, OK: sum.OK, OverTarget: sum.OverTarget, NoData: sum.NoData, Unprotected: sum.Unprotected,
			WorstRPOSeconds: sum.WorstRPOSeconds, WorstRTOSeconds: sum.WorstRTOSeconds,
		},
		Resources: make([]postureRowResource, 0, len(posture)),
	}
	for _, p := range posture {
		resp.Resources = append(resp.Resources, postureRowResource{
			Kind: p.Kind, AppName: p.AppName, Name: p.Name, State: p.State,
			RPOSeconds: p.RPOSeconds, RTOSeconds: p.RTOSeconds,
			TargetRPOSeconds: p.TargetRPOSeconds, TargetRTOSeconds: p.TargetRTOSeconds,
			RPOOverTarget: p.RPOOverTarget, RTOOverTarget: p.RTOOverTarget,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// UnprotectedBackups implements alerting.UnprotectedBackupSource over the live coverage.
func (rt *Router) UnprotectedBackups(ctx context.Context) ([]alerting.UnprotectedResource, error) {
	if rt.backupProtection == nil {
		return nil, nil
	}
	rows, _, err := rt.buildCoverage(ctx)
	if err != nil {
		return nil, err
	}
	var out []alerting.UnprotectedResource
	for _, c := range rows {
		if c.Scratch || c.State != backup.CoverageUnprotected && c.State != backup.CoverageNeverRan {
			continue
		}
		name := c.Name
		if c.Kind == store.BackupResourceKindVolume {
			name = c.AppName + "/" + c.Name
		}
		out = append(out, alerting.UnprotectedResource{Resource: name, NeverRan: c.State == backup.CoverageNeverRan})
	}
	return out, nil
}
