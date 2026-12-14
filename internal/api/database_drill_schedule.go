package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// drillEveryDefault asks PUT drill-schedule to drop the per-database cadence and inherit the global interval.
const drillEveryDefault = "default"

// databaseDrillScheduleStore is optional on the protection store, so test fakes need not implement it.
type databaseDrillScheduleStore interface {
	GetDatabaseDrillSchedule(ctx context.Context, name string) (store.DatabaseDrillSchedule, bool, error)
	SetDatabaseDrillSchedule(ctx context.Context, name string, everyHours int, at time.Time) error
	ClearDatabaseDrillSchedule(ctx context.Context, name string) error
}

type databaseDrillScheduleResource struct {
	Database string `json:"database"`
	// Every is "off", "default" (inherit the global interval) or a cadence such as "7d".
	Every          string `json:"every"`
	EveryHours     int    `json:"every_hours"`
	Inherited      bool   `json:"inherited"`
	EffectiveHours int    `json:"effective_hours"`
}

type setDatabaseDrillScheduleRequest struct {
	Every string `json:"every"`
}

type databaseDrillResource struct {
	ID         string `json:"id"`
	Trigger    string `json:"trigger"`
	Status     string `json:"status"`
	Stage      string `json:"stage,omitempty"`
	ChecksumOK bool   `json:"checksum_ok"`
	RestoreOK  bool   `json:"restore_ok"`
	ContentOK  bool   `json:"content_ok"`
	Bytes      int64  `json:"bytes"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

type databaseDrillsResponse struct {
	Database string                  `json:"database"`
	Keep     int                     `json:"keep"`
	Drills   []databaseDrillResource `json:"drills"`
}

func (rt *Router) drillScheduleStore() (databaseDrillScheduleStore, bool) {
	// ref: eb6865455e38
	s, ok := rt.backupProtectionStore.(databaseDrillScheduleStore)
	return s, ok
}

// drillTrendKeep is how many drill results each database keeps, from the runtime setting.
func (rt *Router) drillTrendKeep(ctx context.Context) int {
	return rt.tunableInt(ctx, runtimesettings.KeyBackupsDrillTrendKeep, "APP_BACKUP_DRILL_TREND_KEEP", 26)
}

func (rt *Router) globalDrillHours(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return int(backup.DefaultDrillInterval / time.Hour)
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupsDrillIntervalHours)
}

func (rt *Router) drillScheduleResource(ctx context.Context, name string, sc store.DatabaseDrillSchedule, found bool) databaseDrillScheduleResource {
	if !found {
		g := rt.globalDrillHours(ctx)
		return databaseDrillScheduleResource{Database: name, Every: drillEveryDefault, Inherited: true, EveryHours: g, EffectiveHours: g}
	}
	return databaseDrillScheduleResource{Database: name, Every: backup.FormatDrillEvery(sc.EveryHours), EveryHours: sc.EveryHours, EffectiveHours: sc.EveryHours}
}

// handleGetDatabaseDrillSchedule handles GET /api/v1/databases/{name}/drill-schedule: the restore drill cadence of one database.
func (rt *Router) handleGetDatabaseDrillSchedule(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ss, ok := rt.drillScheduleStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore drills are not configured on this control plane")
		return
	}
	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: drill schedule: load database failed"); !ok {
		return
	}
	sc, found, err := ss.GetDatabaseDrillSchedule(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: drill schedule: read failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rt.drillScheduleResource(r.Context(), name, sc, found))
}

// handleSetDatabaseDrillSchedule handles PUT /api/v1/databases/{name}/drill-schedule: set how often a restore drill runs (7d, 12h, off or default).
func (rt *Router) handleSetDatabaseDrillSchedule(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ss, ok := rt.drillScheduleStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "restore drills are not configured on this control plane")
		return
	}
	var req setDatabaseDrillScheduleRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: drill schedule: load database failed"); !ok {
		return
	}
	every := strings.ToLower(strings.TrimSpace(req.Every))
	var err error
	switch every {
	case drillEveryDefault:
		err = ss.ClearDatabaseDrillSchedule(r.Context(), name)
	default:
		hours := int(backup.DefaultDatabaseDrillEvery / time.Hour)
		if every != "" {
			var perr error
			if hours, perr = backup.ParseDrillEvery(every); perr != nil {
				writeError(w, http.StatusBadRequest, perr.Error())
				return
			}
		}
		err = ss.SetDatabaseDrillSchedule(r.Context(), name, hours, time.Now())
	}
	if err != nil {
		rt.internalError(w, "api: drill schedule: save failed", err, slog.String("name", name))
		return
	}
	sc, found, err := ss.GetDatabaseDrillSchedule(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: drill schedule: read back failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rt.drillScheduleResource(r.Context(), name, sc, found))
}

// handleListDatabaseDrills handles GET /api/v1/databases/{name}/drills: the kept restore drill results, newest first.
func (rt *Router) handleListDatabaseDrills(w http.ResponseWriter, r *http.Request) {
	if rt.backupProtectionStore == nil {
		writeError(w, http.StatusNotImplemented, "restore drills are not configured on this control plane")
		return
	}
	name := r.PathValue("name")
	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: drill trend: load database failed"); !ok {
		return
	}
	keep := rt.drillTrendKeep(r.Context())
	rows, err := rt.backupProtectionStore.ListBackupDrills(r.Context(), "", "", name, keep)
	if err != nil {
		rt.internalError(w, "api: drill trend: list failed", err, slog.String("name", name))
		return
	}
	out := databaseDrillsResponse{Database: name, Keep: keep, Drills: make([]databaseDrillResource, 0, len(rows))}
	for _, d := range rows {
		out.Drills = append(out.Drills, databaseDrillResource{
			ID: d.ID, Trigger: d.Trigger, Status: d.Status, Stage: d.Stage,
			ChecksumOK: d.ChecksumOK, RestoreOK: d.RestoreOK, ContentOK: d.ContentOK,
			Bytes: d.Bytes, DurationMS: d.DurationMS, Error: d.Error, StartedAt: d.StartedAt, FinishedAt: d.FinishedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// drillFailedAttentionItems raises one inbox item per readable database whose newest restore drill failed.
// It clears on its own once a later drill passes.
func (rt *Router) drillFailedAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.backupProtectionStore == nil || rt.databases == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases for drills failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	visible := make([]string, 0, len(dbs))
	for _, d := range dbs {
		if canSee(d.Name) {
			visible = append(visible, d.Name)
		}
	}
	latest, lerr := rt.latestDrillsByDatabase(ctx, visible)
	if lerr != nil {
		if !errors.Is(lerr, context.Canceled) {
			rt.logger.Warn("api: attention feed: read drills failed", slog.String("error", lerr.Error()))
		}
		return nil
	}
	for _, name := range visible {
		d, ok := latest[name]
		if !ok || d.Status != store.DrillStatusFailed {
			continue
		}
		items = append(items, feedItem(attention.Warning, attention.KindRestoreDrillFailed, name, d.Error, map[string]string{"since": d.StartedAt}))
	}
	return items
}

// latestDrillBatcher returns the newest drill of many databases in one query.
type latestDrillBatcher interface {
	LatestBackupDrillsForDatabases(ctx context.Context, names []string) (map[string]store.BackupDrill, error)
}

// latestDrillsByDatabase batches the newest-drill lookup when the store can, else one query per database.
func (rt *Router) latestDrillsByDatabase(ctx context.Context, names []string) (map[string]store.BackupDrill, error) {
	if b, ok := rt.backupProtectionStore.(latestDrillBatcher); ok {
		return b.LatestBackupDrillsForDatabases(ctx, names)
	}
	out := make(map[string]store.BackupDrill, len(names))
	for _, n := range names {
		drills, err := rt.backupProtectionStore.ListBackupDrills(ctx, "", "", n, 1)
		if err != nil {
			return nil, err
		}
		if len(drills) > 0 {
			out[n] = drills[0]
		}
	}
	return out, nil
}
