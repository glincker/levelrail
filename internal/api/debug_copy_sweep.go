package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// debugCopySweeper holds the pending cleanup timer. It is armed only while copies exist.
type debugCopySweeper struct {
	mu    sync.Mutex
	ctx   context.Context //nolint:containedctx // the process lifetime, set once at boot
	timer *time.Timer
}

// StartDebugCopySweeper removes copies a previous process left behind, then keeps cleaning
// up while any copy exists.
func (rt *Router) StartDebugCopySweeper(ctx context.Context) {
	rt.debugCopySweep.mu.Lock()
	rt.debugCopySweep.ctx = ctx
	rt.debugCopySweep.mu.Unlock()
	go rt.runDebugCopySweep(ctx)
}

func (rt *Router) armDebugCopySweep() {
	s := &rt.debugCopySweep
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil || s.timer != nil {
		return
	}
	ctx := s.ctx
	every := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopySweepIntervalSecs)) * time.Second
	s.timer = time.AfterFunc(every, func() {
		s.mu.Lock()
		s.timer = nil
		s.mu.Unlock()
		if ctx.Err() == nil {
			rt.runDebugCopySweep(ctx)
		}
	})
}

func (rt *Router) runDebugCopySweep(ctx context.Context) {
	left, err := rt.SweepDebugCopies(ctx, time.Now())
	if err != nil {
		rt.logger.Warn("api: debug copy cleanup failed", slog.String("error", err.Error()))
	}
	// A create in flight has no container yet, so it keeps the timer alive too.
	if err != nil || left > 0 || debugCopySlots.busy() {
		rt.armDebugCopySweep()
	}
}

// busy reports whether any slot is held.
func (g *oneShotGuard) busy() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.active) > 0
}

func (g *oneShotGuard) holds(app string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.active[app] > 0
}

// SweepDebugCopies removes copies that expired or stopped, whose app is gone, or whose app
// could no longer get a copy (see debugCopyEndReason), and returns how many are left.
func (rt *Router) SweepDebugCopies(ctx context.Context, now time.Time) (int, error) {
	builder, ok := rt.scheduledTaskRunner.(debugCopyBuilder)
	if !ok || rt.execRuntime == nil {
		return 0, nil
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return 0, err
	}
	copies, err := rt.allDebugCopies(ctx, builder, runtime)
	if err != nil {
		return 0, err
	}
	left := 0
	for i := range copies {
		c := &copies[i]
		app := c.Labels[scheduledtask.DebugCopyAppLabel]
		reason := rt.debugCopyEndReason(ctx, app, c.Labels[appspec.IncarnationLabelKey], c.Labels[scheduledtask.RehearsalLabel] != "")
		// A copy that is not running yet may be between create and start.
		if !now.Before(debugCopyExpiry(c.Labels)) {
			reason = "time limit"
		} else if reason == "" && !c.Running && now.Sub(c.Created) > debugCopyRemoveTimeout {
			reason = "stopped"
		}
		if reason == "" || !rt.removeDebugCopy(ctx, runtime, c.ID) {
			left++
			continue
		}
		rt.auditDebugCopyEnd(ctx, app, c.Labels[scheduledtask.DebugCopyIDLabel], reason, now)
	}
	networks, err := rt.sweepRehearsalNetworks(ctx, builder, runtime)
	return left + networks, err
}

// debugCopyEndReason says why the app may no longer have a copy. A rehearsal is cut off from every
// network but its own, so an outbound policy of the app does not end it.
func (rt *Router) debugCopyEndReason(ctx context.Context, app, incarnation string, rehearsal bool) string {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	switch {
	case errors.Is(err, store.ErrServiceNotFound):
		return "app deleted"
	case err != nil:
		return ""
	case svc.Incarnation != incarnation:
		return "app deleted"
	case !svc.ExecEnabled:
		return "exec access disabled"
	case svc.Egress != nil && !rehearsal:
		return "outbound network policy set"
	case !rt.isLocalNode(svc.NodeID):
		return "app moved to another server"
	}
	if _, ok := rt.appK8sTargetOf(ctx, app); ok {
		return "app moved to a cluster"
	}
	return ""
}

func (rt *Router) auditDebugCopyEnd(ctx context.Context, app, copyID, reason string, at time.Time) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "debug-copies", ActorName: "debug copy cleanup",
		Ability: AbilityRoot, Method: auditMethodEvent, Path: "/api/v1/apps/" + app + "/debug-copies/" + copyID, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(at), ClientKind: auditClientKindSystem, Action: auditActionDebugCopyExpired,
		Detail: "app=" + app + " copy=" + copyID + " reason=" + reason,
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: debug copy expiry audit failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}
