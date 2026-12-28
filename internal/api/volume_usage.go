package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spendcap"
)

type volumeStatusResource struct {
	App           string     `json:"app"`
	Volume        string     `json:"volume"`
	NodeID        string     `json:"node_id,omitempty"`
	Status        string     `json:"status"`
	SampledAt     *time.Time `json:"sampled_at,omitempty"`
	UsedBytes     *int64     `json:"used_bytes,omitempty"`
	CapacityBytes *int64     `json:"capacity_bytes,omitempty"`
	BudgetBytes   int64      `json:"budget_bytes,omitempty"`
	Percent       *float64   `json:"percent,omitempty"`
	// AlertPercent is the live volume alert limit, 0 when that alert is off.
	AlertPercent      float64  `json:"alert_percent,omitempty"`
	GrowthBytesPerDay float64  `json:"growth_bytes_per_day,omitempty"`
	DaysUntilFull     *float64 `json:"days_until_full,omitempty"`
}

// VolumeUsagePolicy reads the live volume alert limits.
func (rt *Router) VolumeUsagePolicy(ctx context.Context) alerting.VolumePolicy {
	// ref: 247b0e89f5d7
	s := rt.RuntimeSettings()
	// Both strings are validated on write; an unparsable env seed leaves that check off.
	budgets, _ := runtimesettings.ParseVolumeBudgets(s.String(ctx, runtimesettings.KeyVolumesSizeBudgets))
	growth, _ := spendcap.ParseBytes(s.String(ctx, runtimesettings.KeyVolumesGrowthAlertPerDay))
	return alerting.VolumePolicy{
		ThresholdPercent:     float64(s.Int(ctx, runtimesettings.KeyVolumesUsageAlertPercent)),
		ForecastWarnDays:     s.Int(ctx, runtimesettings.KeyVolumesForecastWarnDays),
		GrowthBytesPerDay:    growth,
		BackupStaleIntervals: s.Int(ctx, runtimesettings.KeyVolumesBackupStaleIntervals),
		SampleInterval:       s.Duration(ctx, runtimesettings.KeyVolumesUsageSampleInterval),
		Budgets:              budgets,
	}
}

// NodeDiskBytes returns a node's reported disk capacity, zeros when unknown.
func (rt *Router) NodeDiskBytes(nodeID string) (total, free int64) {
	c := rt.nodeCapacity(nodeID)
	if !c.DiskTotalBytes.Known {
		return 0, 0
	}
	return c.DiskTotalBytes.Value, c.DiskFreeBytes.Value
}

// handleVolumeUsage returns size, growth and days until full of every app volume.
func (rt *Router) handleVolumeUsage(w http.ResponseWriter, r *http.Request) {
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	canSeeApp, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: volume usage: app visibility", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: volume usage: list apps", err)
		return
	}
	policy, now := rt.VolumeUsagePolicy(r.Context()), time.Now().UTC()
	vols := slices.DeleteFunc(alerting.ServiceVolumes(svcs), func(v alerting.VolumeRef) bool { return !canSeeApp(v.App) })
	metrics, err := alerting.PrefetchVolumeMetrics(r.Context(), rt.telemetry, vols, now)
	if err != nil {
		rt.internalError(w, "api: volume usage: read samples", err)
		return
	}
	out := []volumeStatusResource{}
	for _, v := range vols {
		s, err := alerting.ReadVolumeStatus(r.Context(), metrics, v, policy, now)
		if err != nil {
			rt.internalError(w, "api: volume usage: read samples", err)
			return
		}
		res := volumeStatusResource{
			App: s.App, Volume: s.Name, NodeID: s.NodeID, Status: s.Status, BudgetBytes: s.BudgetBytes, AlertPercent: policy.ThresholdPercent,
			GrowthBytesPerDay: s.GrowthBytesPerDay, DaysUntilFull: s.DaysUntilFull,
		}
		if s.Status != alerting.VolumeStatusUnmeasured {
			res.SampledAt, res.UsedBytes, res.CapacityBytes, res.Percent = &s.SampledAt, &s.UsedBytes, &s.TotalBytes, &s.Percent
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}
