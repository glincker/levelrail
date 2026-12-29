package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// retentionPreviewStore is the optional history surface the preview reads.
type retentionPreviewStore interface {
	ListSucceededVolumeBackups(ctx context.Context, serviceName, volumeName string) ([]store.BackupHistory, error)
	KeptBackups(ctx context.Context, ids []string) (map[string]string, error)
}

type retentionPreviewRequest struct {
	RetainDaily   *int `json:"retain_daily"`
	RetainWeekly  *int `json:"retain_weekly"`
	RetainMonthly *int `json:"retain_monthly"`
}

type retentionPreviewItem struct {
	ID        string   `json:"id"`
	At        string   `json:"at"`
	SizeBytes int64    `json:"size_bytes"`
	Action    string   `json:"action"`
	Reasons   []string `json:"reasons,omitempty"`
}

type retentionPreviewResource struct {
	ServiceName   string                 `json:"service_name"`
	VolumeName    string                 `json:"volume_name"`
	RetainDaily   int                    `json:"retain_daily"`
	RetainWeekly  int                    `json:"retain_weekly"`
	RetainMonthly int                    `json:"retain_monthly"`
	Active        bool                   `json:"active"`
	DeleteCount   int                    `json:"delete_count"`
	KeepCount     int                    `json:"keep_count"`
	FreedBytes    int64                  `json:"freed_bytes"`
	Items         []retentionPreviewItem `json:"items"`
}

// Preview actions.
const (
	retentionActionKeep   = "keep"
	retentionActionDelete = "delete"
)

// handleRetentionPreview handles
// POST /api/v1/apps/{name}/volumes/{volume}/backup-policy/preview. It lists
// what the next prune would delete under the proposed (or saved) policy and
// never deletes anything.
func (rt *Router) handleRetentionPreview(w http.ResponseWriter, r *http.Request) {
	// ref: 3b8154e58f7d
	ps, ok := rt.backupProtectionStore.(retentionPreviewStore)
	if rt.backupProtectionStore == nil || !ok {
		writeError(w, http.StatusNotImplemented, "backup policies are not configured on this control plane")
		return
	}
	svc, vol := r.PathValue("name"), r.PathValue("volume")
	if _, ok := rt.loadServiceVolume(w, r, svc, vol, "api: retention preview: load service failed"); !ok {
		return
	}
	var req retentionPreviewRequest
	if r.ContentLength != 0 && !decodeReq(w, r, &req) {
		return
	}
	saved, err := rt.backupProtectionStore.GetVolumeBackupPolicy(r.Context(), svc, vol)
	if err != nil && !errors.Is(err, store.ErrVolumeBackupPolicyNotFound) {
		rt.internalError(w, "api: retention preview: load policy failed", err)
		return
	}
	pol := backup.RetentionPolicy{
		Daily:   pick(req.RetainDaily, saved.RetainDaily),
		Weekly:  pick(req.RetainWeekly, saved.RetainWeekly),
		Monthly: pick(req.RetainMonthly, saved.RetainMonthly),
	}
	if pol.Daily < 0 || pol.Weekly < 0 || pol.Monthly < 0 {
		writeError(w, http.StatusBadRequest, "retention counts must not be negative")
		return
	}
	rows, err := ps.ListSucceededVolumeBackups(r.Context(), svc, vol)
	if err != nil {
		rt.internalError(w, "api: retention preview: list backups failed", err)
		return
	}
	res, err := rt.buildRetentionPreview(r.Context(), ps, svc, vol, pol, rows)
	if err != nil {
		rt.internalError(w, "api: retention preview: read backups to keep failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func pick(v *int, fallback int) int {
	if v != nil {
		return *v
	}
	return fallback
}

func (rt *Router) buildRetentionPreview(ctx context.Context, ps retentionPreviewStore, svc, vol string, pol backup.RetentionPolicy, rows []store.BackupHistory) (retentionPreviewResource, error) {
	ids := make([]string, len(rows))
	for i, h := range rows {
		ids[i] = h.ID
	}
	kept, err := ps.KeptBackups(ctx, ids)
	if err != nil {
		return retentionPreviewResource{}, err
	}
	pinned := map[string]bool{}
	if pr, ok := rt.backupProtectionStore.(interface {
		PinnedBackups(ctx context.Context, ids []string) (map[string]bool, error)
	}); ok {
		if pinned, err = pr.PinnedBackups(ctx, ids); err != nil {
			return retentionPreviewResource{}, err
		}
	}
	return planRetentionPreview(svc, vol, pol, rows, pinned, kept), nil
}

// planRetentionPreview is the pure core of the preview: pinned and still
// needed backups and rows with an unreadable start time are kept, exactly as the pruner does.
func planRetentionPreview(svc, vol string, pol backup.RetentionPolicy, rows []store.BackupHistory, pinned map[string]bool, kept map[string]string) retentionPreviewResource {
	res := retentionPreviewResource{
		ServiceName: svc, VolumeName: vol, RetainDaily: pol.Daily, RetainWeekly: pol.Weekly,
		RetainMonthly: pol.Monthly, Active: pol.Active(), Items: []retentionPreviewItem{},
	}
	byID := make(map[string]store.BackupHistory, len(rows))
	items := make([]backup.RetentionItem, 0, len(rows))
	for _, h := range rows {
		byID[h.ID] = h
		if pinned[h.ID] {
			continue
		}
		at, err := time.Parse(time.RFC3339, h.StartedAt)
		if err != nil {
			continue
		}
		items = append(items, backup.RetentionItem{ID: h.ID, At: at, Empty: h.Empty})
	}
	for _, d := range backup.PlanRetention(items, pol) {
		it := retentionPreviewItem{ID: d.ID, At: d.At.UTC().Format(time.RFC3339), SizeBytes: byID[d.ID].SizeBytes, Action: retentionActionKeep, Reasons: d.Reasons}
		expired := res.Active && len(d.Reasons) == 0
		if expired && kept[d.ID] != "" {
			it.Reasons = []string{kept[d.ID]}
		}
		if expired && kept[d.ID] == "" {
			it.Action = retentionActionDelete
			res.DeleteCount++
			res.FreedBytes += it.SizeBytes
		} else {
			res.KeepCount++
		}
		res.Items = append(res.Items, it)
	}
	for _, h := range rows {
		if pinned[h.ID] {
			res.Items = append(res.Items, retentionPreviewItem{ID: h.ID, At: h.StartedAt, SizeBytes: h.SizeBytes, Action: retentionActionKeep, Reasons: []string{"pinned"}})
			res.KeepCount++
		}
	}
	return res
}
