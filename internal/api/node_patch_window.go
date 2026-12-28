package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type patchWindowStore interface {
	GetPatchWindow(ctx context.Context, nodeID string) (store.PatchWindow, bool, error)
	SavePatchWindow(ctx context.Context, w store.PatchWindow) error
	RecordPatchWindowRun(ctx context.Context, w store.PatchWindow) error
	DeletePatchWindow(ctx context.Context, nodeID string) error
	ListPatchWindows(ctx context.Context) ([]store.PatchWindow, error)
}

const (
	patchWindowOK      = "succeeded"
	patchWindowFailed  = "failed"
	patchWindowSkipped = "skipped"
)

type patchWindowResource struct {
	NodeID     string     `json:"node_id"`
	Enabled    bool       `json:"enabled"`
	Weekdays   []int      `json:"weekdays"`
	StartHour  int        `json:"start_hour"`
	Hours      int        `json:"hours"`
	Timezone   string     `json:"timezone,omitempty"`
	Reboot     bool       `json:"reboot"`
	LastStatus string     `json:"last_status,omitempty"`
	LastDetail string     `json:"last_detail,omitempty"`
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
}

func patchWindowView(id string, w store.PatchWindow, found bool) patchWindowResource {
	out := patchWindowResource{NodeID: id, Enabled: found, Weekdays: []int{}}
	if !found {
		return out
	}
	for _, d := range w.Weekdays {
		out.Weekdays = append(out.Weekdays, int(d))
	}
	out.StartHour, out.Hours, out.Timezone, out.Reboot = w.StartHour, w.Hours, w.Timezone, w.Reboot
	out.LastStatus, out.LastDetail = w.LastStatus, w.LastDetail
	if !w.LastRunAt.IsZero() {
		out.LastRunAt = &w.LastRunAt
	}
	return out
}

// patchWindowFromRequest validates a window sent by a client.
func patchWindowFromRequest(req patchWindowResource) (store.PatchWindow, string) {
	w := store.PatchWindow{StartHour: req.StartHour, Hours: req.Hours, Reboot: req.Reboot, Timezone: strings.TrimSpace(req.Timezone)}
	if w.Timezone == "" {
		w.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(w.Timezone); err != nil {
		return w, "unknown timezone"
	}
	if w.StartHour < 0 || w.StartHour > 23 || w.Hours < 1 || w.Hours > 12 {
		return w, "start_hour must be 0 to 23 and hours 1 to 12"
	}
	for _, d := range req.Weekdays {
		if d < 0 || d > 6 {
			return w, "weekdays are 0 (Sunday) to 6"
		}
		if !slices.Contains(w.Weekdays, time.Weekday(d)) {
			w.Weekdays = append(w.Weekdays, time.Weekday(d))
		}
	}
	if len(w.Weekdays) == 0 {
		return w, "pick at least one weekday"
	}
	slices.Sort(w.Weekdays)
	return w, ""
}

func (rt *Router) patchWindows(w http.ResponseWriter, r *http.Request) (patchWindowStore, string, bool) {
	s, ok := any(rt.apps).(patchWindowStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "update windows are not available on this store")
		return nil, "", false
	}
	id := r.PathValue("id")
	if rt.isLocalGuardNode(id) {
		return s, rt.guardKey(id), true
	}
	if !rt.patchNodeExists(w, r, id) {
		return nil, "", false
	}
	return s, id, true
}

// handleGetPatchWindow handles GET /api/v1/nodes/{id}/patch/window.
func (rt *Router) handleGetPatchWindow(w http.ResponseWriter, r *http.Request) {
	s, id, ok := rt.patchWindows(w, r)
	if !ok {
		return
	}
	got, found, err := s.GetPatchWindow(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get patch window failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, patchWindowView(id, got, found))
}

// handleSetPatchWindow handles PUT on the same path; enabled false removes the window.
func (rt *Router) handleSetPatchWindow(w http.ResponseWriter, r *http.Request) {
	s, id, ok := rt.patchWindows(w, r)
	if !ok {
		return
	}
	var req patchWindowResource
	if !decodeReq(w, r, &req) {
		return
	}
	if !req.Enabled {
		if err := s.DeletePatchWindow(r.Context(), id); err != nil {
			rt.internalError(w, "api: delete patch window failed", err, slog.String("node_id", id))
			return
		}
		writeJSON(w, http.StatusOK, patchWindowView(id, store.PatchWindow{}, false))
		return
	}
	next, problem := patchWindowFromRequest(req)
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	next.NodeID = id
	if err := s.SavePatchWindow(r.Context(), next); err != nil {
		rt.internalError(w, "api: save patch window failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, patchWindowView(id, next, true))
}

// StartPatchWindows installs security updates on servers whose window is open.
func (rt *Router) StartPatchWindows(ctx context.Context) {
	s, ok := any(rt.apps).(patchWindowStore)
	if !ok {
		return
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNodesPatchWindowCheck)):
			}
			rt.runDuePatchWindows(ctx, s, time.Now(), rt.patchWindowRun)
		}
	}()
}

// runDuePatchWindows updates one server at a time; after a failure the rest of this round is skipped.
func (rt *Router) runDuePatchWindows(ctx context.Context, s patchWindowStore, now time.Time, run func(context.Context, store.PatchWindow) (string, string)) {
	windows, err := s.ListPatchWindows(ctx)
	if err != nil {
		rt.logger.Error("api: patch windows: list failed", slog.String("error", err.Error()))
		return
	}
	failed := false
	for _, w := range windows {
		loc, err := time.LoadLocation(w.Timezone)
		if err != nil {
			continue
		}
		key, due := hostpatch.WindowKey(now, loc, w.Weekdays, w.StartHour, w.Hours)
		if !due || key == w.LastWindow {
			continue
		}
		w.LastWindow, w.LastRunAt = key, now
		if failed {
			w.LastStatus, w.LastDetail = patchWindowSkipped, "an earlier server failed to update"
		} else {
			// Recorded first, so a restart caused by the update cannot run the window twice.
			w.LastStatus, w.LastDetail = patchRunRunning, ""
			if err := s.RecordPatchWindowRun(ctx, w); err != nil {
				rt.logger.Error("api: patch windows: record failed", slog.String("error", err.Error()))
				continue
			}
			w.LastStatus, w.LastDetail = run(ctx, w)
			failed = w.LastStatus == patchWindowFailed
		}
		if err := s.RecordPatchWindowRun(ctx, w); err != nil {
			rt.logger.Error("api: patch windows: record failed", slog.String("error", err.Error()))
		}
	}
}

// patchWindowRun previews then applies through the same handlers as a manual update, keeping every guard.
func (rt *Router) patchWindowRun(ctx context.Context, w store.PatchWindow) (string, string) {
	reason, err := rt.patchFreezeReason(ctx, w.NodeID)
	if err != nil {
		return patchWindowFailed, "could not check freeze windows"
	}
	if reason != "" {
		return patchWindowSkipped, reason
	}
	base, err := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	if err != nil {
		return patchWindowFailed, err.Error()
	}
	var preview nodePatchPreviewResponse
	if err := callPatchHandler(base, rt.handleNodePatchPreview, w.NodeID, "preview", nodePatchPreviewRequest{Refresh: true}, &preview); err != nil {
		return patchWindowFailed, err.Error()
	}
	if len(preview.Packages) == 0 {
		return patchWindowOK, "no security updates"
	}
	reboot, note := w.Reboot, ""
	if reboot {
		n, err := rt.patchWorkloadCount(ctx, w.NodeID)
		if err != nil || n > 0 {
			reboot, note = false, "; not rebooted because apps or databases run here"
		}
	}
	var run nodePatchRun
	body := nodePatchApplyRequest{PreviewID: preview.PreviewID, RebootIfRequired: reboot, Confirm: true}
	if err := callPatchHandler(base, rt.handleNodePatchApply, w.NodeID, "apply", body, &run); err != nil {
		return patchWindowFailed, err.Error()
	}
	run, err = rt.waitPatchRun(ctx, rt.patcher(), w.NodeID, run)
	if err != nil {
		return patchWindowFailed, err.Error()
	}
	if run.RebootRequired && !run.RebootScheduled && note == "" {
		note = "; a reboot is needed"
	}
	return patchWindowOK, strings.Join(run.Packages, ", ") + note
}
