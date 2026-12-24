package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Runtime settings for idle preview expiry; both apply on the next sweep.
const (
	KeyPreviewIdleDays       = "deploy.preview_idle_days"
	KeyPreviewIdleGraceHours = "deploy.preview_idle_grace_hours"
)

const (
	maxPreviewIdleDays       = 365
	maxPreviewIdleGraceHours = 24 * 30
)

func init() {
	// ref: 064db1896087
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPreviewIdleDays, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "0", Apply: runtimesettings.ApplyLive,
		CheckValue:  rangeCheck(0, maxPreviewIdleDays),
		Title:       "Preview idle expiry (days)",
		Description: "Days a preview may go without a deploy before it is queued for removal. Keep this shorter than the preview lifetime, which removes a preview with no notice. Needs the audit log. A notice is written to the audit log first and the preview is removed after the grace period. 0 turns this off.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPreviewIdleGraceHours, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindInt,
		Default: "24", Apply: runtimesettings.ApplyLive,
		CheckValue:  rangeCheck(1, maxPreviewIdleGraceHours),
		Title:       "Preview idle grace period (hours)",
		Description: "Hours between the idle notice and the removal of an idle preview. A new deploy in that window cancels the removal.",
	})
}

func rangeCheck(lo, hi int) func(string) error {
	return func(canonical string) error {
		if n, err := strconv.Atoi(canonical); err != nil || n < lo || n > hi {
			return fmt.Errorf("value must be between %d and %d", lo, hi)
		}
		return nil
	}
}

type previewIdleAction int

const (
	previewIdleNone previewIdleAction = iota
	previewIdleNotice
	previewIdleDelete
)

// previewIdleNotices remembers when each idle preview was announced. Kept in
// memory so no schema is needed: a restart only repeats the notice and
// restarts the grace, it never deletes without one.
var previewIdleNotices = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// previewIdleDecision is the pure idle rule. A preview records no request
// signal, so idle is time since its last deploy (UpdatedAt), pushed out by an
// operator extension. The notice always comes a sweep before the delete.
func previewIdleDecision(p store.PreviewEnvironment, idle, grace time.Duration, now, notified time.Time) previewIdleAction {
	if idle <= 0 {
		return previewIdleNone
	}
	updated, err := time.Parse(time.RFC3339Nano, p.UpdatedAt)
	if err != nil {
		return previewIdleNone
	}
	idleSince := updated
	if p.ExtendedUntil != "" {
		if ext, perr := time.Parse(time.RFC3339Nano, p.ExtendedUntil); perr == nil && ext.After(idleSince) {
			idleSince = ext
		}
	}
	if now.Before(idleSince.Add(idle)) {
		return previewIdleNone
	}
	if notified.IsZero() || notified.Before(idleSince) {
		return previewIdleNotice
	}
	if now.Before(notified.Add(grace)) {
		return previewIdleNone
	}
	return previewIdleDelete
}

// previewIdlePending reports whether an idle notice is waiting out its grace.
func previewIdlePending(id string) bool {
	previewIdleNotices.Lock()
	defer previewIdleNotices.Unlock()
	return !previewIdleNotices.at[id].IsZero()
}

func previewIdleForget(id string) {
	previewIdleNotices.Lock()
	delete(previewIdleNotices.at, id)
	previewIdleNotices.Unlock()
}

// prunePreviewIdleNotices drops notices for previews no longer listed.
func prunePreviewIdleNotices(all []store.PreviewEnvironment) {
	live := make(map[string]struct{}, len(all))
	for _, p := range all {
		live[p.ID] = struct{}{}
	}
	previewIdleNotices.Lock()
	defer previewIdleNotices.Unlock()
	for id := range previewIdleNotices.at {
		if _, ok := live[id]; !ok {
			delete(previewIdleNotices.at, id)
		}
	}
}

// previewUnchanged re-reads the row right before a delete so a deploy that
// landed after the sweep listed it is never torn down.
func (rt *Router) previewUnchanged(ctx context.Context, p store.PreviewEnvironment) bool {
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil || cur == nil {
		return false
	}
	return cur.ID == p.ID && cur.Status != store.PreviewStatusDeploying &&
		cur.UpdatedAt == p.UpdatedAt && cur.ExtendedUntil == p.ExtendedUntil
}

// sweepIdlePreview applies the idle rule to one preview. removed is true when
// the preview was torn down so the caller skips the TTL check.
func (rt *Router) sweepIdlePreview(ctx context.Context, p store.PreviewEnvironment, now time.Time) (removed bool, err error) {
	// A notice left over from when the feature was on would keep the TTL sweep
	// skipping this preview forever.
	if rt.runtimeSettings == nil || rt.auditLog == nil {
		previewIdleForget(p.ID)
		return false, nil
	}
	days := rt.runtimeSettings.Int(ctx, KeyPreviewIdleDays)
	if days <= 0 {
		previewIdleForget(p.ID)
		return false, nil
	}
	grace := time.Duration(max(rt.runtimeSettings.Int(ctx, KeyPreviewIdleGraceHours), 1)) * time.Hour
	idle := time.Duration(days) * 24 * time.Hour

	previewIdleNotices.Lock()
	notified := previewIdleNotices.at[p.ID]
	previewIdleNotices.Unlock()

	switch previewIdleDecision(p, idle, grace, now, notified) {
	case previewIdleNotice:
		if err := rt.recordPreviewIdleAudit(ctx, "preview.idle.notice", p, "removal after "+grace.String()+" unless redeployed"); err != nil {
			return false, err
		}
		previewIdleNotices.Lock()
		previewIdleNotices.at[p.ID] = now
		previewIdleNotices.Unlock()
	case previewIdleDelete:
		if !rt.previewUnchanged(ctx, p) {
			previewIdleForget(p.ID)
			return false, nil
		}
		status, msg := rt.teardownIdlePreviewRecord(ctx, p, "This preview was idle for "+strconv.Itoa(days)+" days and was removed.")
		if status == http.StatusConflict {
			previewIdleForget(p.ID)
			return false, nil
		}
		if status >= http.StatusInternalServerError {
			return false, fmt.Errorf("preview %q (app %q pr #%d): %s", p.ID, p.AppName, p.PRNumber, msg)
		}
		if status == http.StatusMultiStatus {
			// Partial teardown: the row stays removing, keep the notice.
			return false, rt.recordPreviewIdleAudit(ctx, "preview.idle.remove_failed", p, msg)
		}
		previewIdleForget(p.ID)
		if err := rt.recordPreviewIdleAudit(ctx, "preview.idle.removed", p, ""); err != nil {
			rt.logger.Warn("api: preview idle removal audit failed", slog.String("error", err.Error()))
		}
		return true, nil
	case previewIdleNone:
		if !notified.IsZero() {
			// Redeployed or extended: the pending notice no longer applies.
			previewIdleForget(p.ID)
		}
	}
	return false, nil
}

func (rt *Router) recordPreviewIdleAudit(ctx context.Context, action string, p store.PreviewEnvironment, reason string) error {
	return rt.recordPreviewSystemAudit(ctx, "preview-idle", "preview idle expiry", action, p, reason)
}

// recordPreviewSystemAudit writes an audit entry for something Levelrail did to a preview by itself.
func (rt *Router) recordPreviewSystemAudit(ctx context.Context, actorID, actorName, action string, p store.PreviewEnvironment, reason string) error {
	d, _ := json.Marshal(map[string]any{"app": p.AppName, "pr": p.PRNumber, "preview": p.PreviewAppID, "reason": reason})
	err := rt.saveAuditEntryErr(ctx, store.AuditEntry{
		ActorType: auditActorSystem, ActorID: actorID, ActorName: actorName,
		Ability: AbilityRoot, Method: http.MethodPost, Path: "/api/v1/previews/" + p.ID, StatusCode: http.StatusOK,
		ClientKind: "system", Action: action, Detail: string(d),
	})
	if err != nil {
		return fmt.Errorf("preview %q: audit %s: %w", p.ID, action, err)
	}
	rt.logger.Info("api: preview system action", slog.String("action", action), slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber))
	return nil
}
