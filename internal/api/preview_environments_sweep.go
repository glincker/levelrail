package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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

// SweepStalePreviewEnvironments tears down every preview environment
// last updated before now minus effectivePreviewTTL, reusing
// teardownPreviewRecord, the exact same deletion path the pull-request-
// closed webhook and the manual teardown route already use. One
// preview's teardown failure never blocks the rest, the same "one broken
// resource must not block others" principle every other periodic loop
// in this codebase follows (alerting.Engine.Tick, backup.Scheduler.Tick,
// scheduledtask.Scheduler.Tick).
//
// A partial teardown (http.StatusMultiStatus) counts as handled, not an
// error: teardownPreviewRecord already marks the row Failed with a
// reason and bumps its UpdatedAt, so the next sweep won't immediately
// retry the same broken preview every tick.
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
	for _, p := range all {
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
		status, message := rt.teardownIdlePreviewRecord(ctx, p, "This preview expired after "+ttl.String()+" without updates and was removed.")
		if status == http.StatusConflict {
			continue
		}
		if status >= http.StatusInternalServerError {
			errs = append(errs, fmt.Errorf("preview %q (app %q pr #%d): %s", p.ID, p.AppName, p.PRNumber, message))
			continue
		}
		swept++
		rt.logger.Info("api: swept stale preview environment",
			slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber),
			slog.String("preview_app_id", p.PreviewAppID), slog.String("updated_at", p.UpdatedAt))
	}
	return swept, errors.Join(errs...)
}

// StartPreviewSweeper calls SweepStalePreviewEnvironments on interval
// until ctx is done, matching the shape of every other periodic loop in
// this codebase (backup.Scheduler.Run, scheduledtask.Scheduler.Run,
// alerting.Engine.Run).
func (rt *Router) StartPreviewSweeper(ctx context.Context, interval time.Duration) {
	footprint.Schedule(ctx, "preview sweep", interval, rt.logger, func(ctx context.Context) error {
		_, err := rt.SweepStalePreviewEnvironments(ctx)
		_, branchErr := rt.SweepStaleBranchDeploys(ctx)
		_, expiryErr := rt.SweepAppExpiry(ctx, time.Now())
		return errors.Join(err, branchErr, expiryErr)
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
