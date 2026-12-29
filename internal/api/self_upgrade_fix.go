package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

const attemptFailureListLimit = 200

const (
	msgNewerAttempt = "a newer upgrade attempt exists, so rolling this one back would drop everything written since. Roll back the newest failed attempt, or pick a restore point on Settings > Updates"
	msgNewerVersion = "the control plane changed version after this attempt, so rolling it back would drop everything written since. If you mean to, pick a restore point on Settings > Updates"
	msgNoHistory    = "the upgrade history cannot be read, so it is unknown whether a later upgrade happened. Try again, or pick a restore point on Settings > Updates"
)

// rollbackRefusal says why rolling the attempt back could drop later writes, or "".
func (rt *Router) rollbackRefusal(ctx context.Context, item selfUpgradeAttemptItem) string {
	if !item.newest {
		return msgNewerAttempt
	}
	finished, err := time.Parse(time.RFC3339Nano, item.FinishedAt)
	if rt.upgradeHistory == nil || err != nil {
		return msgNoHistory
	}
	// An installer upgrade records no attempt, only a history row.
	entries, err := rt.upgradeHistory.ListUpgradeHistory(ctx, upgradeHistoryLimit)
	if err != nil {
		rt.logger.Warn("api: read upgrade history for rollback failed", slog.String("attempt", item.ID), slog.String("error", err.Error()))
		return msgNoHistory
	}
	for _, e := range entries {
		// The attempt's own releases can boot late: the old one coming back, or the new one still marked as ours.
		own := e.ToVersion == item.FromVersion || (e.ToVersion == item.ToVersion && e.Method == upgradehistory.MethodSelfUpgrade)
		if e.OccurredAt.After(finished) && !own {
			return msgNewerVersion
		}
	}
	return ""
}

// attemptFailure types a failed attempt and trims the buttons to what this
// host can actually do right now.
func (rt *Router) attemptFailure(ctx context.Context, item selfUpgradeAttemptItem) *selfupgrade.StepFailure {
	if item.FailedStep == "" || item.Outcome == selfupgrade.OutcomeSucceeded || item.Outcome == selfupgrade.OutcomeRunning {
		return nil
	}
	f := selfupgrade.ClassifyFailure(item.FailedStep, item.Error)
	temporary := false
	for _, s := range item.Steps {
		if s.Name == item.FailedStep && s.Status == selfupgrade.StatusFailed {
			f.Check, temporary = s.Check, s.Temporary
		}
	}
	if f.Rollbackable && (item.Outcome == selfupgrade.OutcomeRolledBack || rt.restorePointForAttempt(item) == "" || rt.rollbackRefusal(ctx, item) != "") {
		f.Rollbackable = false
	}
	if f.Primary == selfupgrade.FixActionRollback && !f.Rollbackable {
		f.Primary = selfupgrade.FixActionRetry
		if !f.Retryable {
			f.Primary = selfupgrade.FixActionNone
		}
	}
	switch {
	case item.Outcome == selfupgrade.OutcomeRefused:
		// An attempt that failed before a target was known has nothing to run again.
		f = f.WithRetry(temporary && item.ToVersion != "")
	case temporary:
		f = f.WithRetry(true)
	}
	return &f
}

// restorePointForAttempt returns the restore point this attempt took, or "".
// A point of another attempt for the same version holds different data.
func (rt *Router) restorePointForAttempt(item selfUpgradeAttemptItem) string {
	if rt.dataDir == "" {
		return ""
	}
	pts, err := selfupgrade.NewRestorePoints(rt.dataDir).List()
	if err != nil {
		return ""
	}
	for _, p := range pts {
		if p.AttemptID == item.ID && p.Version == item.FromVersion && p.HasBinary {
			return p.ID
		}
	}
	return ""
}

func (rt *Router) findSelfUpgradeAttempt(ctx context.Context, id string) (selfUpgradeAttemptItem, bool) {
	rows, err := rt.selfUpgrade.store.ListSelfUpgradeAttempts(ctx, attemptFailureListLimit)
	if err != nil {
		return selfUpgradeAttemptItem{}, false
	}
	for i, row := range rows {
		if row.ID == id {
			item := toSelfUpgradeItem(row)
			item.newest = i == 0
			item.Failure = rt.attemptFailure(ctx, item)
			return item, true
		}
	}
	return selfUpgradeAttemptItem{}, false
}

// failedAttempt loads the attempt and writes the error response itself when
// the attempt cannot be acted on.
func (rt *Router) failedAttempt(w http.ResponseWriter, r *http.Request) (selfUpgradeAttemptItem, bool) {
	if rt.selfUpgrade == nil || rt.dataDir == "" {
		writeError(w, http.StatusNotImplemented, "self-upgrade is not configured")
		return selfUpgradeAttemptItem{}, false
	}
	rt.reapUpgrades(r.Context())
	item, ok := rt.findSelfUpgradeAttempt(r.Context(), r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "upgrade attempt not found")
		return item, false
	}
	if item.Failure == nil {
		writeError(w, http.StatusConflict, "this attempt has no failed step to act on")
		return item, false
	}
	if id, err := rt.runningSelfUpgradeID(); err != nil || id != "" {
		writeError(w, http.StatusConflict, "an upgrade is running or did not finish; wait for it or run self-upgrade --recover on the host")
		return item, false
	}
	return item, true
}

func (rt *Router) attemptInitiator(w http.ResponseWriter, r *http.Request) (string, bool) {
	_, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "cannot resolve the requesting user")
		return "", false
	}
	return "dashboard:" + sanitizeInitiator(firstNonEmpty(actorName, actorID)), true
}

// handleSelfUpgradeAttemptFix handles POST .../attempts/{id}/fix: it runs the
// auto fix the failure points at (disk cleanup) and reports its outcome.
func (rt *Router) handleSelfUpgradeAttemptFix(w http.ResponseWriter, r *http.Request) {
	item, ok := rt.failedAttempt(w, r)
	if !ok {
		return
	}
	if item.Failure.FixID == "" {
		writeError(w, http.StatusConflict, "this failure has no automatic fix; use Retry or Roll back")
		return
	}
	if !rt.fixitReady(w) {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	_, _, actor, _ := rt.currentActor(r)
	apply := rt.fixitEngine().Apply
	if req.Confirm {
		apply = rt.fixitEngine().ApplyConfirmed
	}
	res, err := apply(withRequestHost(r.Context(), r.Host), item.Failure.FixID, actor, nil)
	if errors.Is(err, fixit.ErrConfirmRequired) {
		writeError(w, http.StatusBadRequest, fixConfirmMessage)
		return
	}
	if err != nil {
		rt.internalError(w, "api: apply upgrade failure fix failed", err)
		return
	}
	rt.logger.Info("api: upgrade failure fix applied", slog.String("attempt", item.ID), slog.String("fix", item.Failure.FixID), slog.String("outcome", string(res.Outcome)))
	writeJSON(w, http.StatusOK, res)
}

type selfUpgradeRetryRequest struct {
	// SkipRestoreCheck is accepted only after the restore check itself failed.
	SkipRestoreCheck bool `json:"skip_restore_check,omitempty"`
}

// handleSelfUpgradeAttemptRetry handles POST .../attempts/{id}/retry: it runs
// the same upgrade again, which restarts from the first step and skips none.
func (rt *Router) handleSelfUpgradeAttemptRetry(w http.ResponseWriter, r *http.Request) {
	item, ok := rt.failedAttempt(w, r)
	if !ok {
		return
	}
	if !item.Failure.Retryable {
		writeError(w, http.StatusConflict, "this failure cannot be retried from the dashboard")
		return
	}
	var req selfUpgradeRetryRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.SkipRestoreCheck && item.Failure.Cause != selfupgrade.CauseRestoreCheck {
		writeError(w, http.StatusConflict, "the restore check can only be skipped after it failed")
		return
	}
	if ok, why := rt.selfUpgrade.canLaunch(); !ok {
		writeError(w, http.StatusConflict, "this host cannot apply the upgrade from the dashboard: "+why)
		return
	}
	initiator, ok := rt.attemptInitiator(w, r)
	if !ok || !rt.allowRunningWork(w, r, false, nil) {
		return
	}
	args := []string{"--to", item.ToVersion, "--yes", "--initiator", initiator, "--json"}
	if len(item.Acked) > 0 {
		args = append(args, "--ack", strings.Join(item.Acked, ","))
	}
	if req.SkipRestoreCheck {
		args = append(args, "--skip-restore-check")
	}
	if err := rt.selfUpgrade.launch(r.Context(), args); err != nil {
		rt.logger.Error("api: retry self-upgrade failed", slog.String("attempt", item.ID), slog.String("error", err.Error()))
		if errors.Is(err, selfupgrade.ErrBusy) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the upgrade on the host")
		return
	}
	rt.logger.Info("api: self-upgrade retry started", slog.String("attempt", item.ID), slog.String("to", item.ToVersion), slog.String("initiator", initiator), slog.Bool("skip_restore_check", req.SkipRestoreCheck))
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "started", "target_version": item.ToVersion})
}

// handleSelfUpgradeAttemptRollback handles POST .../attempts/{id}/rollback: it
// restores the pre-upgrade restore point that attempt took.
func (rt *Router) handleSelfUpgradeAttemptRollback(w http.ResponseWriter, r *http.Request) {
	item, ok := rt.failedAttempt(w, r)
	if !ok {
		return
	}
	if !item.Failure.Rollbackable {
		if selfupgrade.ClassifyFailure(item.FailedStep, item.Error).Rollbackable {
			if why := rt.rollbackRefusal(r.Context(), item); why != "" {
				writeError(w, http.StatusConflict, why)
				return
			}
		}
		writeError(w, http.StatusConflict, "no restore point is available to roll this attempt back to")
		return
	}
	if ok, why := rt.selfUpgrade.canRestore(); !ok {
		writeError(w, http.StatusConflict, "this host cannot restore from the dashboard: "+why)
		return
	}
	pointID := rt.restorePointForAttempt(item)
	initiator, ok := rt.attemptInitiator(w, r)
	if !ok {
		return
	}
	if err := rt.selfUpgrade.restore(r.Context(), []string{"--id", pointID, "--initiator", initiator, "--json"}); err != nil {
		rt.logger.Error("api: start attempt rollback failed", slog.String("attempt", item.ID), slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "could not start the restore on the host")
		return
	}
	rt.logger.Info("api: attempt rollback started", slog.String("attempt", item.ID), slog.String("restore_point", pointID), slog.String("initiator", initiator))
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "started", "restore_point": pointID, "version": item.FromVersion})
}
