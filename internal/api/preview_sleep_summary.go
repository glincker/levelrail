package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/prpreview"
	"github.com/glincker/levelrail/internal/store"
)

type previewIdleResource struct {
	PRNumber int    `json:"pr_number"`
	App      string `json:"preview_app"`
	prpreview.Idle
}

type previewIdleReport struct {
	// IdleSleepMinutes is what applies to new deploys; 0 means previews never sleep.
	IdleSleepMinutes int                   `json:"idle_sleep_minutes"`
	Previews         []previewIdleResource `json:"previews"`
	Asleep           int                   `json:"asleep"`
	FreedBytes       int64                 `json:"freed_bytes"`
	GiBHours7d       *float64              `json:"memory_gib_hours_7d"`
}

// handlePreviewIdleReport reports which previews sleep and the memory that saves.
func (rt *Router) handlePreviewIdleReport(w http.ResponseWriter, r *http.Request) {
	// ref: b733a8b37c18
	ctx, name := r.Context(), r.PathValue("name")
	previews, err := rt.previewEnvironments.ListPreviewEnvironmentsByApp(ctx, name)
	if err != nil {
		rt.internalError(w, "api: preview idle report failed", err, slog.String("name", name))
		return
	}
	out := previewIdleReport{
		IdleSleepMinutes: previewIdleSleepMinutes(rt.previewSettings(ctx, name)),
		Previews:         make([]previewIdleResource, 0, len(previews)),
	}
	now := time.Now().UTC()
	// Only enabled rows are listed; a missing name is the disabled zero value, as a single read gives.
	settings := map[string]store.AppSleep{}
	sleepReadable := rt.appSleep != nil
	if sleepReadable && len(previews) > 0 {
		rows, err := rt.appSleep.ListAppSleep(ctx)
		if err != nil {
			rt.logger.Warn("api: preview idle report: read sleep failed", slog.String("error", err.Error()), slog.String("name", name))
			sleepReadable = false
		}
		for _, row := range rows {
			settings[row.ServiceName] = row
		}
	}
	listed := make([]store.PreviewEnvironment, 0, len(previews))
	members := make([][]store.DesiredService, 0, len(previews))
	var names []string
	for _, p := range previews {
		services, err := rt.previewServices(ctx, p.PreviewAppID)
		if err != nil {
			rt.logger.Warn("api: preview idle report: list services failed", slog.String("error", err.Error()), slog.String("preview_app", p.PreviewAppID))
			continue
		}
		listed, members = append(listed, p), append(members, services)
		for _, s := range services {
			if !isPreviewMail(s) && sleepReadable {
				names = append(names, s.Name)
			}
		}
	}
	// An app whose stats read fails is absent, so it reports no memory.
	stats := map[string]store.SleepStats{}
	if events := rt.sleepEvents(); events != nil && len(names) > 0 {
		stats = rt.overviewSleepStats(ctx, events, names, now)
	}
	for i, p := range listed {
		var states []prpreview.IdleService
		for _, s := range members[i] {
			if isPreviewMail(s) || !sleepReadable {
				continue
			}
			setting := settings[s.Name]
			state := prpreview.IdleService{Sleeping: setting.Sleeping, IdleMinutes: setting.IdleMinutes}
			if st, ok := stats[s.Name]; ok {
				if st.LastMemoryBytes != nil {
					v := float64(*st.LastMemoryBytes)
					state.MemoryBytes = &v
				}
				state.GiBHours7d = toSleepSavingsResource(st.Savings7d).MemoryGiBHours
			}
			states = append(states, state)
		}
		idle := prpreview.SummarizeIdle(states)
		out.Previews = append(out.Previews, previewIdleResource{PRNumber: p.PRNumber, App: p.PreviewAppID, Idle: idle})
		if idle.Asleep {
			out.Asleep++
		}
		out.FreedBytes += idle.FreedBytes
		if idle.GiBHours7d != nil {
			if out.GiBHours7d == nil {
				out.GiBHours7d = new(float64)
			}
			*out.GiBHours7d += *idle.GiBHours7d
		}
	}
	writeJSON(w, http.StatusOK, out)
}
