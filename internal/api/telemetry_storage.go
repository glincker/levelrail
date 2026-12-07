package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// TelemetryStorageStore is the disk usage and budget surface of the telemetry database.
type TelemetryStorageStore interface {
	DiskUsage(ctx context.Context) (telemetry.DiskUsage, error)
	DailyGrowth(ctx context.Context, u telemetry.DiskUsage, logRetention time.Duration) (map[string]int64, error)
	PreviewBudget(ctx context.Context, b telemetry.DiskBudget) (telemetry.BudgetPlan, telemetry.DiskUsage, error)
	ReclaimBudget(ctx context.Context, b telemetry.DiskBudget) (telemetry.ReclaimResult, error)
}

// WithTelemetryStorageStore turns on the telemetry storage routes and doctor check.
func WithTelemetryStorageStore(s TelemetryStorageStore) Option {
	// ref: ee2b67c4a24d
	return func(rt *Router) { rt.telemetryStorage.store = s }
}

// AuditActionTelemetryReclaim is the audit event for a manual telemetry trim.
const AuditActionTelemetryReclaim = "telemetry.reclaim"

// doctorUsageCacheTTL keeps doctor runs from rescanning a large telemetry database.
const doctorUsageCacheTTL = 10 * time.Minute

type telemetryStorageState struct {
	store TelemetryStorageStore
	mu    sync.Mutex
	at    time.Time
	usage telemetry.DiskUsage
	net   map[string]int64
}

func (c *telemetryStorageState) invalidate() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

type telemetrySourceResource struct {
	Source            string `json:"source"`
	Bytes             int64  `json:"bytes"`
	Rows              int64  `json:"rows"`
	Trimmable         bool   `json:"trimmable"`
	GrowthBytesPerDay int64  `json:"growth_bytes_per_day"`
}

type telemetryStorageResource struct {
	BudgetBytes    int64                     `json:"budget_bytes"`
	BudgetAuto     bool                      `json:"budget_auto"`
	Enforce        bool                      `json:"enforce"`
	FloorBytes     int64                     `json:"floor_bytes"`
	LiveBytes      int64                     `json:"live_bytes"`
	FileBytes      int64                     `json:"file_bytes"`
	FreeBytes      int64                     `json:"free_bytes"`
	DiskTotalBytes int64                     `json:"disk_total_bytes"`
	OverBudget     bool                      `json:"over_budget"`
	DaysUntilFull  *float64                  `json:"days_until_full"`
	Shrinks        bool                      `json:"shrinks"`
	Estimated      bool                      `json:"estimated"`
	Sources        []telemetrySourceResource `json:"sources"`
}

type telemetryCutResource struct {
	Source string   `json:"source"`
	Rows   int64    `json:"rows"`
	Bytes  int64    `json:"bytes"`
	Until  string   `json:"until,omitempty"`
	Apps   []string `json:"apps"`
}

type telemetryPreviewRequest struct {
	BudgetMB *int `json:"budget_mb,omitempty"`
}

type telemetryPreviewResource struct {
	BudgetBytes int64                  `json:"budget_bytes"`
	LiveBytes   int64                  `json:"live_bytes"`
	TargetBytes int64                  `json:"target_bytes"`
	NeedBytes   int64                  `json:"need_bytes"`
	UnmetBytes  int64                  `json:"unmet_bytes"`
	OverBudget  bool                   `json:"over_budget"`
	Enforce     bool                   `json:"enforce"`
	Cuts        []telemetryCutResource `json:"cuts"`
}

type telemetryReclaimResource struct {
	BeforeBytes int64                  `json:"before_bytes"`
	AfterBytes  int64                  `json:"after_bytes"`
	Done        bool                   `json:"done"`
	UnmetBytes  int64                  `json:"unmet_bytes"`
	Deleted     []telemetryCutResource `json:"deleted"`
}

func (rt *Router) dataDiskTotal() int64 {
	if rt.dataDir == "" {
		return 0
	}
	total, _, err := telemetry.HostDiskBytes(rt.dataDir)
	if err != nil {
		return 0
	}
	return total
}

func (rt *Router) diskBudgetOf(ctx context.Context, b runtimesettings.TelemetryBudget) telemetry.DiskBudget {
	return telemetry.DiskBudget{Bytes: b.Bytes, Enforce: b.Enforce, FloorBytes: b.FloorBytes,
		LogRetention: rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogsRetention)}
}

// TelemetryDiskBudget is the live budget the maintenance sweep applies.
func (rt *Router) TelemetryDiskBudget(ctx context.Context) telemetry.DiskBudget {
	return rt.diskBudgetOf(ctx, rt.runtimeSettings.TelemetryBudget(ctx, rt.dataDiskTotal()))
}

// telemetryUsage serves usage and growth from a cache no older than maxAge: both scan the telemetry database.
func (rt *Router) telemetryUsage(ctx context.Context, maxAge time.Duration) (telemetry.DiskUsage, map[string]int64, error) {
	c := &rt.telemetryStorage
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < maxAge {
		return c.usage, c.net, nil
	}
	u, err := c.store.DiskUsage(ctx)
	if err != nil {
		return u, nil, err
	}
	net, err := c.store.DailyGrowth(ctx, u, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogsRetention))
	if err != nil {
		return u, nil, err
	}
	c.usage, c.net, c.at = u, net, time.Now()
	return u, net, nil
}

func (rt *Router) telemetryStorageReport(ctx context.Context, maxAge time.Duration) (telemetryStorageResource, error) {
	u, net, err := rt.telemetryUsage(ctx, maxAge)
	if err != nil {
		return telemetryStorageResource{}, err
	}
	total := rt.dataDiskTotal()
	b := rt.runtimeSettings.TelemetryBudget(ctx, total)
	out := telemetryStorageResource{
		BudgetBytes: b.Bytes, BudgetAuto: b.Auto, Enforce: b.Enforce, FloorBytes: b.FloorBytes,
		LiveBytes: u.LiveBytes, FileBytes: u.FileBytes, FreeBytes: u.FreeBytes, DiskTotalBytes: total,
		OverBudget: b.Bytes > 0 && u.LiveBytes > b.Bytes, Shrinks: u.Shrinks, Estimated: u.Estimated,
		Sources: make([]telemetrySourceResource, 0, len(u.Sources)),
	}
	var daily int64
	for _, s := range u.Sources {
		daily += net[s.Source]
		out.Sources = append(out.Sources, telemetrySourceResource{Source: s.Source, Bytes: s.Bytes, Rows: s.Rows,
			Trimmable: s.Cuttable > 0, GrowthBytesPerDay: net[s.Source]})
	}
	out.DaysUntilFull = telemetry.ForecastDays(u.LiveBytes, b.Bytes, float64(daily)/(24*60))
	return out, nil
}

func (rt *Router) telemetryStorageReady(w http.ResponseWriter) bool {
	if rt.telemetryStorage.store == nil {
		writeError(w, http.StatusNotImplemented, "telemetry storage is not available on this control plane")
		return false
	}
	return true
}

// handleGetTelemetryStorage handles GET /api/v1/system/telemetry/storage.
func (rt *Router) handleGetTelemetryStorage(w http.ResponseWriter, r *http.Request) {
	if !rt.telemetryStorageReady(w) {
		return
	}
	res, err := rt.telemetryStorageReport(r.Context(), logUsageCacheTTL)
	if err != nil {
		rt.internalError(w, "api: telemetry storage report failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// telemetryCuts renders cuts, naming only apps canSee allows; databases and nodes are never named.
func telemetryCuts(cuts []telemetry.BudgetCut, canSee func(string) bool) []telemetryCutResource {
	out := make([]telemetryCutResource, 0, len(cuts))
	for _, c := range cuts {
		row := telemetryCutResource{Source: c.Source, Rows: c.Rows, Bytes: c.Bytes, Apps: []string{}}
		if !c.Until.IsZero() {
			row.Until = c.Until.Format(time.RFC3339)
		}
		for _, id := range c.ResourceIDs {
			if app, ok := strings.CutPrefix(id, logBudgetResourcePrefix); ok && canSee(app) {
				row.Apps = append(row.Apps, app)
			}
		}
		out = append(out, row)
	}
	return out
}

// handlePreviewTelemetryStorage handles POST /api/v1/system/telemetry/storage/preview. It deletes nothing.
func (rt *Router) handlePreviewTelemetryStorage(w http.ResponseWriter, r *http.Request) {
	if !rt.telemetryStorageReady(w) {
		return
	}
	var req telemetryPreviewRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	ctx := r.Context()
	total := rt.dataDiskTotal()
	b := rt.runtimeSettings.TelemetryBudget(ctx, total)
	if req.BudgetMB != nil {
		if err := runtimesettings.CheckTelemetryBudgetMB(*req.BudgetMB); err != nil {
			writeError(w, http.StatusBadRequest, "budget_mb: "+err.Error())
			return
		}
		b = rt.runtimeSettings.TelemetryBudgetFor(ctx, total, *req.BudgetMB)
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: telemetry preview: visibility", err)
		return
	}
	plan, _, err := rt.telemetryStorage.store.PreviewBudget(ctx, rt.diskBudgetOf(ctx, b))
	if err != nil {
		rt.internalError(w, "api: telemetry preview failed", err)
		return
	}
	writeJSON(w, http.StatusOK, telemetryPreviewResource{
		BudgetBytes: plan.BudgetBytes, LiveBytes: plan.LiveBytes, TargetBytes: plan.TargetBytes,
		NeedBytes: plan.NeedBytes, UnmetBytes: plan.UnmetBytes, OverBudget: plan.Over(), Enforce: b.Enforce,
		Cuts: telemetryCuts(plan.Cuts, canSee),
	})
}

// handleReclaimTelemetryStorage handles POST /api/v1/system/telemetry/storage/reclaim: one bounded pass.
func (rt *Router) handleReclaimTelemetryStorage(w http.ResponseWriter, r *http.Request) {
	if !rt.telemetryStorageReady(w) {
		return
	}
	ctx := r.Context()
	b := rt.TelemetryDiskBudget(ctx)
	if b.Bytes <= 0 {
		writeError(w, http.StatusConflict, "no telemetry disk budget is set (telemetry.disk_budget_mb is 0)")
		return
	}
	if !b.Enforce {
		writeError(w, http.StatusConflict, "enforcement is off: nothing is deleted until telemetry.disk_budget_enforce is on")
		return
	}
	res, err := rt.telemetryStorage.store.ReclaimBudget(ctx, b)
	rt.telemetryStorage.invalidate()
	if err == nil || len(res.Deleted) > 0 {
		rt.auditTelemetryReclaim(r, res)
	}
	if err != nil {
		rt.internalError(w, "api: telemetry reclaim failed", err)
		return
	}
	writeJSON(w, http.StatusOK, telemetryReclaimResource{
		BeforeBytes: res.BeforeBytes, AfterBytes: res.AfterBytes, Done: res.Done, UnmetBytes: res.UnmetBytes,
		Deleted: telemetryCuts(res.Deleted, func(string) bool { return false }),
	})
}

// auditTelemetryReclaim records who deleted telemetry and how much; a failed pass reports what its cuts removed.
func (rt *Router) auditTelemetryReclaim(r *http.Request, res telemetry.ReclaimResult) {
	if rt.auditLog == nil {
		return
	}
	var rows, cut int64
	for _, c := range res.Deleted {
		rows, cut = rows+c.Rows, cut+c.Bytes
	}
	removed := max(res.BeforeBytes-res.AfterBytes, 0)
	if removed == 0 {
		removed = cut
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: telemetry reclaim audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionTelemetryReclaim,
		Detail:     fmt.Sprintf(`{"bytes_removed":%d,"rows":%d}`, removed, rows),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: telemetry reclaim audit save failed", slog.String("error", err.Error()))
	}
}
