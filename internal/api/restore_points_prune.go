package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/diskfree"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/kit/diskspace"
)

// restorePointPrunePreview says what the next upgrade's prune would remove
// under the live keep and size settings. It never removes anything.
type restorePointPrunePreview struct {
	Keep          int      `json:"keep"`
	MaxMB         int      `json:"max_mb"`
	TotalBytes    int64    `json:"total_bytes"`
	WouldRemove   []string `json:"would_remove"`
	FreedBytes    int64    `json:"freed_bytes"`
	DiskSharePct  float64  `json:"disk_share_pct"`
	DiskShareWarn int      `json:"disk_share_warn_pct"`
}

func (rt *Router) restorePointPrune(ctx context.Context) *restorePointPrunePreview {
	// ref: 2bb980b9e471
	if rt.dataDir == "" || rt.runtimeSettings == nil {
		return nil
	}
	pts, err := selfupgrade.NewRestorePoints(rt.dataDir).List()
	if err != nil {
		return nil
	}
	out := &restorePointPrunePreview{
		Keep:          rt.runtimeSettings.Int(ctx, runtimesettings.KeyUpdatesRestorePointsKeep),
		MaxMB:         rt.runtimeSettings.Int(ctx, runtimesettings.KeyUpdatesRestorePointsMaxMB),
		DiskShareWarn: rt.runtimeSettings.Int(ctx, runtimesettings.KeyUpdatesRestorePointsDiskPct),
		WouldRemove:   []string{},
	}
	sizes := map[string]int64{}
	for _, p := range pts {
		out.TotalBytes += p.SizeBytes
		sizes[p.ID] = p.SizeBytes
	}
	for _, id := range selfupgrade.PrunePlan(pts, out.Keep, int64(out.MaxMB)<<20) {
		out.WouldRemove = append(out.WouldRemove, id)
		out.FreedBytes += sizes[id]
	}
	if st, err := diskfree.Stat(rt.dataDir); err == nil && st.Total > 0 {
		out.DiskSharePct = float64(out.TotalBytes) * 100 / float64(st.Total)
	}
	return out
}

func (rt *Router) doctorCheckRestorePoints(ctx context.Context) doctorCheckResource {
	const code, name = "restore_points_disk", "Upgrade restore points"
	p := rt.restorePointPrune(ctx)
	if p == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "restore points are not configured"}
	}
	msg := fmt.Sprintf("%s used, %.1f%% of the data disk", diskspace.HumanBytes(p.TotalBytes), p.DiskSharePct)
	if p.DiskShareWarn > 0 && p.DiskSharePct > float64(p.DiskShareWarn) {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Message: msg + fmt.Sprintf(", above the %d%% limit", p.DiskShareWarn),
			Fix: "lower updates.restore_points_keep or updates.restore_points_max_mb in runtime settings"}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: msg}
}
