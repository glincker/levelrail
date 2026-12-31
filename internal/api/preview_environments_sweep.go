package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// defaultPreviewTTL is how long a preview environment can go with no
// webhook update (a synchronize push, or the pull-request-closed event
// itself) before SweepStalePreviewEnvironments tears it down. This is
// the fallback for a missed webhook delivery: webhook_deliveries.go's
// own history feature exists specifically because deliveries can fail,
// and a preview whose close event never arrived would otherwise leak
// forever. Overridable via APP_PREVIEW_TTL (cmd/levelrail/main.go's
// previewTTL, WithPreviewTTL), the project's "no hardcoded thresholds"
// rule.
const defaultPreviewTTL = 7 * 24 * time.Hour

var previewSweepRunning sync.Map // routers mid-sweep

var previewPullCursor sync.Map // router to the last preview its capped sweep asked about

func (rt *Router) effectivePreviewTTL() time.Duration {
	// The saved setting wins so operators can change it without a restart.
	if rt.runtimeSettings != nil {
		if h := rt.runtimeSettings.Int(context.Background(), KeyPreviewTTLHours); h > 0 {
			return time.Duration(h) * time.Hour
		}
	}
	if rt.previewTTL > 0 {
		return rt.previewTTL
	}
	return defaultPreviewTTL
}

// SweepStalePreviewEnvironments finishes teardowns that failed or were
// interrupted, removes previews whose pull request is closed, and tears
// down every preview environment last updated before now minus
// effectivePreviewTTL, reusing teardownPreviewRecord, the exact same deletion path the pull-request-
// closed webhook and the manual teardown route already use. One
// preview's teardown failure never blocks the rest, the same "one broken
// resource must not block others" principle every other periodic loop
// in this codebase follows (alerting.Engine.Tick, backup.Scheduler.Tick,
// scheduledtask.Scheduler.Tick).
//
// A partial teardown (http.StatusMultiStatus) is neither swept nor an
// error: its row stays marked removing with what is left, and the next
// tick retries it.
func (rt *Router) SweepStalePreviewEnvironments(ctx context.Context) (swept int, err error) {
	// The periodic loop and the manual route must not sweep at once.
	if _, busy := previewSweepRunning.LoadOrStore(rt, struct{}{}); busy {
		return 0, nil
	}
	defer previewSweepRunning.Delete(rt)
	all, listErr := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if listErr != nil {
		return 0, fmt.Errorf("api: sweep stale preview environments: list: %w", listErr)
	}
	settings, listErr := rt.previewEnvironments.ListPreviewAppSettings(ctx)
	if listErr != nil {
		return 0, fmt.Errorf("api: sweep stale preview environments: list settings: %w", listErr)
	}

	prunePreviewIdleNotices(all)
	now := time.Now().UTC()
	var errs []error
	// Unfinished removals go first, so a slow git host never delays them.
	for _, p := range all {
		if !previewRemovalPending(p) {
			continue
		}
		gone, retryErr := rt.sweepPreview(ctx, p, "This preview was removed.")
		if retryErr != nil {
			errs = append(errs, retryErr)
		}
		if gone {
			swept++
		}
	}
	live := slices.DeleteFunc(all, previewRemovalPending)
	// A sweep that ran out of git host calls goes on after the last preview it asked about.
	if last, ok := previewPullCursor.LoadAndDelete(rt); ok {
		if at := slices.IndexFunc(live, func(p store.PreviewEnvironment) bool { return p.ID == last }); at >= 0 {
			live = slices.Concat(live[at+1:], live[:at+1])
		}
	}
	lookups := newPreviewPullLookups(rt.previewLimitsLive(ctx, store.PreviewAppSettings{}).MaxTotal)
	defer func() {
		if lookups.spent() {
			previewPullCursor.Store(rt, lookups.last)
		}
	}()
	for _, p := range live {
		// A restart inside the stuck window is missed by the startup sweep, so it is rechecked here.
		if stuck, stuckErr := rt.failStuckPreview(ctx, p, now); stuck || stuckErr != nil {
			if stuckErr != nil {
				errs = append(errs, stuckErr)
			}
			continue
		}
		if settleErr := rt.settleStartingPreview(ctx, p, now); settleErr != nil {
			errs = append(errs, settleErr)
		}
		// Covers a close event that was missed or that a restart dropped.
		if rt.previewPullClosed(ctx, lookups, p) && rt.previewUnchanged(ctx, p) {
			gone, closedErr := rt.sweepPreview(ctx, p, "The pull request was closed or merged, so this preview was removed.")
			if closedErr != nil {
				errs = append(errs, closedErr)
			}
			if gone {
				swept++
			}
			continue
		}
		gone, idleErr := rt.sweepIdlePreview(ctx, p, now)
		if idleErr != nil {
			errs = append(errs, idleErr)
		}
		if gone {
			swept++
			continue
		}
		ttl := rt.previewTTLFor(settings[p.AppName])
		expires, ok := previewExpiry(p, ttl)
		if !ok || !now.After(expires) {
			continue
		}
		// A pending idle notice is honoured until its grace ends.
		if previewIdlePending(p.ID) || !rt.previewUnchanged(ctx, p) {
			continue
		}
		gone, staleErr := rt.sweepPreview(ctx, p, "This preview expired after "+ttl.String()+" without updates and was removed.")
		if staleErr != nil {
			errs = append(errs, staleErr)
		}
		if gone {
			swept++
		}
	}
	// Catches slots freed by a stop or a failed deploy, which remove nothing.
	rt.startQueuedPreviews(ctx)
	return swept, errors.Join(errs...)
}

// sweepPreview removes one preview for the sweep. gone is true only when nothing is left: a busy
// or changed preview and a partial teardown are both false without an error.
func (rt *Router) sweepPreview(ctx context.Context, p store.PreviewEnvironment, reason string) (gone bool, err error) {
	status, message := rt.teardownIdlePreviewRecord(ctx, p, reason)
	if status >= http.StatusInternalServerError {
		return false, fmt.Errorf("preview %q (app %q pr #%d): %s", p.ID, p.AppName, p.PRNumber, message)
	}
	if status != http.StatusOK {
		return false, nil
	}
	rt.auditPreviewSweep(ctx, p, reason)
	rt.logger.Info("api: swept preview environment",
		slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber),
		slog.String("preview_app_id", p.PreviewAppID), slog.String("updated_at", p.UpdatedAt))
	return true, nil
}

// auditPreviewSweep records a removal no person asked for. The preview is already gone, so a failed
// write is only logged.
func (rt *Router) auditPreviewSweep(ctx context.Context, p store.PreviewEnvironment, reason string) {
	if rt.auditLog == nil {
		return
	}
	var err error
	if previewIdlePending(p.ID) && previewRemovalPending(p) {
		// The idle rule started this removal, so it ends under the idle rule's own action.
		previewIdleForget(p.ID)
		err = rt.recordPreviewIdleAudit(ctx, "preview.idle.removed", p, reason)
	} else {
		err = rt.recordPreviewSystemAudit(ctx, "preview-sweep", "preview sweep", "preview.sweep.removed", p, reason)
	}
	if err != nil {
		rt.logger.Warn("api: preview sweep removal audit failed", slog.String("error", err.Error()))
	}
}

// StartPreviewSweeper calls SweepStalePreviewEnvironments on interval
// until ctx is done, matching the shape of every other periodic loop in
// this codebase (backup.Scheduler.Run, scheduledtask.Scheduler.Run,
// alerting.Engine.Run). It must be called before the reconcile engine runs:
// fork previews are detached from shared databases before it returns.
func (rt *Router) StartPreviewSweeper(ctx context.Context, interval time.Duration) {
	rt.startForkPreviewCleanup(ctx)
	footprint.Schedule(ctx, "preview sweep", interval, rt.logger, func(ctx context.Context) error {
		_, err := rt.SweepStalePreviewEnvironments(ctx)
		_, branchErr := rt.SweepStaleBranchDeploys(ctx)
		_, expiryErr := rt.SweepAppExpiry(ctx, time.Now())
		return errors.Join(err, branchErr, expiryErr, rt.eachForkPreview(ctx, rt.secureForkPreview))
	})
}

// handleSweepPreviewEnvironments handles POST /api/v1/previews/sweep:
// the manual trigger alongside StartPreviewSweeper's own periodic loop,
// for an operator who wants the TTL fallback to run right now instead
// of waiting for its next tick.
func (rt *Router) handleSweepPreviewEnvironments(w http.ResponseWriter, r *http.Request) {
	swept, err := rt.SweepStalePreviewEnvironments(r.Context())
	if err != nil {
		rt.logger.Error("api: sweep preview environments failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "sweep failed")
		return
	}
	writeJSON(w, http.StatusOK, sweepPreviewEnvironmentsResponse{Swept: swept})
}

type sweepPreviewEnvironmentsResponse struct {
	Swept int `json:"swept"`
}

// previewExpiry is when p is removed if nothing touches it: its last update
// plus the TTL, or a later operator extension. ok is false for a row with an
// unreadable timestamp, which the sweep leaves alone.
func previewExpiry(p store.PreviewEnvironment, ttl time.Duration) (time.Time, bool) {
	updatedAt, err := time.Parse(time.RFC3339Nano, p.UpdatedAt)
	if err != nil {
		return time.Time{}, false
	}
	expires := updatedAt.Add(ttl)
	if p.ExtendedUntil != "" {
		if ext, perr := time.Parse(time.RFC3339Nano, p.ExtendedUntil); perr == nil && ext.After(expires) {
			expires = ext
		}
	}
	return expires, true
}
