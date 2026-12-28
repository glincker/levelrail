package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

const janitorHistoryDefault = 20

// NewJanitor builds the cleanup engine over this router's stores and attaches
// it, so the API, the disk Fix button and the reconcile loop share one engine.
func (rt *Router) NewJanitor(db janitor.Store, dk janitor.Docker) *janitor.Engine {
	batch, maxBatches := tokenCleanupBounds()
	eng := janitor.New(janitor.Deps{
		Store:             db,
		Docker:            dk,
		DiskFree:          rt.fixitDiskFree,
		Held:              func(ctx context.Context) string { return rt.orphanReaper.AskNow(ctx).Held },
		DesiredContainers: rt.pruneKeepNames,
		ProtectedImages:   rt.stoppedAppImages,
		OrphanVolumes: func(ctx context.Context) ([]docker.NamedVolume, error) {
			if rt.orphanedVolumes == nil {
				return nil, nil
			}
			vols, err := rt.computeOrphanedVolumes(ctx)
			kept := rt.orphanReaper.Ask().Kept(orphans.KindVolume)
			return slices.DeleteFunc(vols, func(v docker.NamedVolume) bool { return slices.Contains(kept, v.Name) }), err
		},
		RemoveVolume: func(ctx context.Context, name string) error {
			if rt.orphanedVolumes == nil {
				return errors.New("volume management is not configured")
			}
			if prot, why := rt.volumeLock(name); prot {
				return fmt.Errorf("volume %q kept: %s", name, why)
			}
			// Asked again: a restore or a decision may have come since the stage started.
			ask := rt.orphanReaper.Ask()
			if ask.Held != "" {
				return fmt.Errorf("volume %q kept: %s", name, ask.Held)
			}
			if slices.Contains(ask.Kept(orphans.KindVolume), name) {
				return fmt.Errorf("volume %q kept: somebody decided to keep it after a restore", name)
			}
			return rt.orphanedVolumes.RemoveVolume(ctx, name)
		},
		Logger:          rt.logger,
		TokenWindows:    rt.tokenWindows,
		TokenBatch:      batch,
		TokenMaxBatches: maxBatches,
		Audit:           rt.recordTokenCleanupAudit,
	})
	rt.janitor = eng
	rt.janitorStore = db
	rt.installJanitorVolumeLock()
	return eng
}

type janitorStatusResource struct {
	Policy         janitor.Policy      `json:"policy"`
	FreePercent    float64             `json:"free_percent"`
	FreeBytes      int64               `json:"free_bytes"`
	TotalBytes     int64               `json:"total_bytes"`
	Pressure       bool                `json:"pressure"`
	LastRun        *janitor.Report     `json:"last_run,omitempty"`
	Quarantine     []janitorQuarantine `json:"quarantine"`
	TotalReclaimed int64               `json:"total_reclaimed_bytes"`
	// AutoReclaimInactive says why disk.auto_reclaim is on but will do nothing.
	AutoReclaimInactive string `json:"auto_reclaim_inactive,omitempty"`
}

type janitorQuarantine struct {
	Name          string    `json:"name"`
	SizeBytes     int64     `json:"size_bytes"`
	FirstSeen     time.Time `json:"first_seen"`
	DeletableAt   time.Time `json:"deletable_at"`
	DeleteEnabled bool      `json:"delete_enabled"`
	Ready         bool      `json:"ready"`
}

func (rt *Router) janitorReady(w http.ResponseWriter) bool {
	if rt.janitor == nil || rt.janitorStore == nil {
		writeError(w, http.StatusNotImplemented, "cleanup is not configured on this control plane")
		return false
	}
	return true
}

// handleGetJanitor returns the cleanup schedule and its recent state.
//
// handleGetJanitor handles GET /api/v1/system/janitor.
func (rt *Router) handleGetJanitor(w http.ResponseWriter, r *http.Request) {
	if !rt.janitorReady(w) {
		return
	}
	ctx := r.Context()
	policy, err := janitor.LoadPolicy(ctx, rt.janitorStore)
	if err != nil {
		rt.internalError(w, "api: load janitor policy failed", err)
		return
	}
	res := janitorStatusResource{Policy: policy, FreePercent: -1, Quarantine: []janitorQuarantine{}}
	if free, total, derr := rt.fixitDiskFree(ctx); derr == nil && total > 0 {
		res.FreeBytes, res.TotalBytes = free, total
		res.FreePercent = float64(free) * 100 / float64(total)
		res.Pressure = res.FreePercent < policy.DiskFreeBudgetPercent
	}
	if rs := rt.RuntimeSettings(); !policy.Enabled && rs != nil && rs.Bool(ctx, runtimesettings.KeyDiskAutoReclaim) {
		res.AutoReclaimInactive = autoReclaimPolicyOff
	}
	runs, err := rt.janitor.History(ctx, 50)
	if err != nil {
		rt.internalError(w, "api: janitor history failed", err)
		return
	}
	for i := range runs {
		if i == 0 {
			res.LastRun = &runs[0]
		}
		if !runs[i].DryRun {
			res.TotalReclaimed += runs[i].ReclaimedBytes
		}
	}
	held, err := rt.janitorStore.ListJanitorQuarantine(ctx, "volume")
	if err != nil {
		rt.internalError(w, "api: janitor quarantine failed", err)
		return
	}
	hold := time.Duration(policy.VolumeQuarantineDays) * 24 * time.Hour
	for _, q := range held {
		due := q.FirstSeen.Add(hold)
		res.Quarantine = append(res.Quarantine, janitorQuarantine{
			Name: q.Name, SizeBytes: q.SizeBytes, FirstSeen: q.FirstSeen, DeletableAt: due,
			DeleteEnabled: policy.DeleteOrphanVolumes, Ready: policy.DeleteOrphanVolumes && !time.Now().Before(due),
		})
	}
	writeJSON(w, http.StatusOK, res)
}

// handleUpdateJanitorPolicy handles PUT /api/v1/system/janitor/policy.
func (rt *Router) handleUpdateJanitorPolicy(w http.ResponseWriter, r *http.Request) {
	if !rt.janitorReady(w) {
		return
	}
	policy, err := janitor.LoadPolicy(r.Context(), rt.janitorStore)
	if err != nil {
		rt.internalError(w, "api: load janitor policy failed", err)
		return
	}
	if err := decodeJSONBody(r, &policy); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	_, _, actor, _ := rt.currentActor(r)
	if err := janitor.SavePolicy(r.Context(), rt.janitorStore, policy, actor, time.Now()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

// janitorRunRequest is the optional body of a run. Items limits the pass to the
// listed items; the same body with dry_run=true previews exactly that set.
type janitorRunRequest struct {
	Items *[]janitor.ItemSelection `json:"items"`
}

func (rt *Router) janitorActor(r *http.Request) *janitor.Actor {
	typ, _, name, ok := rt.currentActor(r)
	if !ok {
		return nil
	}
	kind := janitor.ActorUser
	if typ == store.PrincipalTypeToken {
		kind = janitor.ActorToken
	}
	return &janitor.Actor{Name: name, Kind: kind}
}

// handleRunJanitor runs the cleanup job now, or previews what it would remove.
//
// handleRunJanitor handles POST /api/v1/system/janitor/run. dry_run=true
// previews without changing anything. force=false waits for disk pressure.
func (rt *Router) handleRunJanitor(w http.ResponseWriter, r *http.Request) {
	if !rt.janitorReady(w) {
		return
	}
	q := r.URL.Query()
	opts := janitor.Options{Trigger: janitor.TriggerManual, DryRun: q.Get("dry_run") == "true", Force: q.Get("force") != "false", Actor: rt.janitorActor(r)}
	var body janitorRunRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.Items != nil {
		if len(*body.Items) == 0 {
			writeError(w, http.StatusBadRequest, "items must list at least one stage")
			return
		}
		opts.Items = *body.Items
	}
	rep, err := rt.janitor.Run(r.Context(), opts)
	if errors.Is(err, janitor.ErrBusy) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: janitor run failed", err, slog.Bool("dry_run", opts.DryRun))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// handleListJanitorRuns handles GET /api/v1/system/janitor/runs.
func (rt *Router) handleListJanitorRuns(w http.ResponseWriter, r *http.Request) {
	if !rt.janitorReady(w) {
		return
	}
	limit := janitorHistoryDefault
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
		limit = v
	}
	runs, err := rt.janitor.History(r.Context(), limit)
	if err != nil {
		rt.internalError(w, "api: janitor history failed", err)
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

const (
	autoReclaimPolicyOff = "auto reclaim is on but the cleanup policy is off, so nothing is reclaimed: turn on the cleanup policy"
	autoReclaimRunsKept  = 200
)

// recordReclaimFailure puts a reclaim that did nothing into cleanup history, where the user looks.
func (rt *Router) recordReclaimFailure(ctx context.Context, reason string) {
	rt.logger.Warn("auto reclaim failed", slog.String("error", reason))
	run := store.JanitorRun{ID: ids.MustHex(8), StartedAt: time.Now().UTC(), Trigger: janitor.TriggerAutoReclaim, FreePercent: -1, Body: "[]", Error: reason}
	if err := rt.janitorStore.InsertJanitorRun(ctx, run, autoReclaimRunsKept); err != nil {
		rt.logger.Error("auto reclaim: record failure", slog.String("error", err.Error()))
	}
}

// ReclaimOnLowDisk is the disk guard's low-space hook. It removes only unused
// images and idle build cache, and stands down while a build runs or another
// pass holds the janitor.
func (rt *Router) ReclaimOnLowDisk(ctx context.Context) {
	rs := rt.RuntimeSettings()
	if rt.janitor == nil || rt.janitorStore == nil || rs == nil || !rs.Bool(ctx, runtimesettings.KeyDiskAutoReclaim) {
		return
	}
	policy, err := janitor.LoadPolicy(ctx, rt.janitorStore)
	if err != nil {
		rt.recordReclaimFailure(ctx, err.Error())
		return
	}
	if !policy.Enabled {
		rt.recordReclaimFailure(ctx, autoReclaimPolicyOff)
		return
	}
	if len(rt.activeBuilds()) > 0 {
		rt.logger.Info("auto reclaim skipped, a build is running")
		return
	}
	rep, err := rt.janitor.Run(ctx, janitor.Options{
		Trigger: janitor.TriggerAutoReclaim, DryRun: policy.DryRun, Force: true,
		Stages: []janitor.Stage{janitor.StageImages, janitor.StageBuildCache},
	})
	switch {
	case errors.Is(err, janitor.ErrBusy):
		rt.logger.Info("auto reclaim skipped, a cleanup pass is running")
	case err != nil:
		rt.recordReclaimFailure(ctx, err.Error())
	default:
		rt.logger.Info("auto reclaim done", slog.Int64("reclaimed_bytes", rep.ReclaimedBytes), slog.Bool("dry_run", rep.DryRun))
	}
}

// ReclaimCooldown reads the minimum gap between automatic reclaims.
func (rt *Router) ReclaimCooldown() time.Duration {
	minutes := 60
	if rs := rt.RuntimeSettings(); rs != nil {
		minutes = rs.Int(context.Background(), runtimesettings.KeyDiskAutoReclaimCooldown)
	}
	return time.Duration(minutes) * time.Minute
}

// janitorDiskFix runs a forced, real pass for the disk Fix button and returns the bytes freed.
func (rt *Router) janitorDiskFix(ctx context.Context) (int64, error) {
	rep, err := rt.janitor.Run(ctx, janitor.Options{Trigger: janitor.TriggerDiskFix, Force: true})
	if err != nil {
		return 0, fmt.Errorf("cleanup: %w", err)
	}
	if rep.Error != "" {
		return rep.ReclaimedBytes, errors.New(rep.Error)
	}
	return rep.ReclaimedBytes, nil
}
