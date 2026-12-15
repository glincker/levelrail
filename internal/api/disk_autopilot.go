package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/nodecapacity"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const diskAutopilotBodyLimit = 1 << 12

// DiskAutopilotHooks are the notification and persistence pieces the boot code supplies.
type DiskAutopilotHooks struct {
	Notify     func(ctx context.Context, text string)
	LastDigest func(ctx context.Context) time.Time
	MarkDigest func(ctx context.Context, at time.Time)
}

// SetDiskAutopilotHooks stores the hooks before the autopilot is first used.
func (rt *Router) SetDiskAutopilotHooks(h DiskAutopilotHooks) { rt.autopilotHooks = h }

// DiskAutopilot returns the autopilot over this router's janitor, or nil when cleanup is not configured.
func (rt *Router) DiskAutopilot() *janitor.Autopilot {
	// ref: e7bf1c2eb882
	rs := rt.RuntimeSettings()
	if rt.janitor == nil || rs == nil {
		return nil
	}
	rt.autopilotOnce.Do(func() {
		rt.autopilot = janitor.NewAutopilot(janitor.AutopilotDeps{
			Runner: rt.janitor,
			Settings: func(ctx context.Context) janitor.AutopilotSettings {
				d := rs.DiskAutopilot(ctx)
				return janitor.AutopilotSettings{Enabled: d.Enabled, ThresholdFreePercent: d.ThresholdFreePercent, MaxReclaimBytes: d.MaxReclaimBytes,
					Cooldown: d.Cooldown, CacheMaxAge: d.CacheMaxAge, DigestEvery: d.DigestEvery}
			},
			Busy:          func() bool { return len(rt.activeBuilds()) > 0 },
			Audit:         rt.recordAutopilotAudit,
			Notify:        rt.autopilotHooks.Notify,
			NodesNearFull: rt.nodesNearFull,
			LastDigest:    rt.autopilotHooks.LastDigest,
			MarkDigest:    rt.autopilotHooks.MarkDigest,
		})
	})
	return rt.autopilot
}

// nodesNearFull names nodes whose disk is at warn or critical, with the used percent only.
func (rt *Router) nodesNearFull(ctx context.Context) []string {
	if rt.nodeGuard == nil || rt.nodes == nil {
		return nil
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range nodes {
		s, have := rt.nodeSample(n.ID)
		if !have {
			continue
		}
		th, _ := rt.guardThresholds(ctx, n.ID)
		for _, m := range nodecapacity.Evaluate(s, th).Metrics {
			if m.Name == "disk" && (m.Level == nodecapacity.LevelWarn || m.Level == nodecapacity.LevelCritical) {
				out = append(out, fmt.Sprintf("%s %.0f%%", n.ID, m.Percent))
			}
		}
	}
	return out
}

// recordAutopilotAudit writes kind, count and bytes only, never an image or volume name.
func (rt *Router) recordAutopilotAudit(ctx context.Context, action, detail string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: autopilot audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "disk-autopilot", ActorName: "disk autopilot",
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/system/disk-autopilot/run", StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: action, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save autopilot audit failed", slog.String("error", err.Error()))
	}
}

func (rt *Router) autopilotReady(w http.ResponseWriter) *janitor.Autopilot {
	ap := rt.DiskAutopilot()
	if ap == nil {
		writeError(w, http.StatusNotImplemented, "the disk autopilot is not configured on this control plane")
	}
	return ap
}

type diskAutopilotStatusResource struct {
	janitor.AutopilotStatus
	FreePercent float64 `json:"free_percent"`
}

// handleGetDiskAutopilot returns the autopilot settings, free space and last run.
//
// handleGetDiskAutopilot handles GET /api/v1/system/disk-autopilot.
func (rt *Router) handleGetDiskAutopilot(w http.ResponseWriter, r *http.Request) {
	ap := rt.autopilotReady(w)
	if ap == nil {
		return
	}
	st, err := ap.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disk autopilot status failed", err)
		return
	}
	free := -1.0
	if f, total, ferr := rt.fixitDiskFree(r.Context()); ferr == nil && total > 0 {
		free = float64(f) * 100 / float64(total)
	}
	writeJSON(w, http.StatusOK, diskAutopilotStatusResource{AutopilotStatus: st, FreePercent: free})
}

type diskAutopilotEnableRequest struct {
	Enabled bool `json:"enabled"`
}

// handlePutDiskAutopilot handles PUT /api/v1/system/disk-autopilot. It flips the runtime setting.
func (rt *Router) handlePutDiskAutopilot(w http.ResponseWriter, r *http.Request) {
	ap := rt.autopilotReady(w)
	if ap == nil {
		return
	}
	req, ok := decodeJSON[diskAutopilotEnableRequest](w, r, diskAutopilotBodyLimit)
	if !ok {
		return
	}
	raw, err := json.Marshal(req.Enabled)
	if err != nil {
		rt.internalError(w, "api: disk autopilot encode failed", err)
		return
	}
	if _, err := rt.RuntimeSettings().Set(r.Context(), runtimesettings.KeyDiskAutopilot, raw, rt.actorForRequest(r)); err != nil {
		rt.internalError(w, "api: disk autopilot setting failed", err)
		return
	}
	st, err := ap.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disk autopilot status failed", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleRunDiskAutopilot runs the autopilot now, or previews what it would remove.
//
// handleRunDiskAutopilot handles POST /api/v1/system/disk-autopilot/run. dry_run=true previews only.
func (rt *Router) handleRunDiskAutopilot(w http.ResponseWriter, r *http.Request) {
	ap := rt.autopilotReady(w)
	if ap == nil {
		return
	}
	res, err := ap.Run(r.Context(), r.URL.Query().Get("dry_run") == "true", false)
	if errors.Is(err, janitor.ErrBusy) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: disk autopilot run failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
