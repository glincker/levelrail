package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgradehistory"
)

const selfUpgradeReasonLimit = 200

// selfUpgradeAttentionItems raises one item for an upgrade that failed or went back. Attempts cover
// releases that never booted; history covers installer rollbacks. A later upgrade or an ack clears it.
func (rt *Router) selfUpgradeAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 8fa8ba314365
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	var history []store.UpgradeHistoryEntry
	if rt.upgradeHistory != nil {
		h, err := rt.upgradeHistory.ListUpgradeHistory(r.Context(), upgradeHistoryLimit)
		if err != nil {
			rt.logger.Warn("api: attention feed: list upgrade history failed", slog.String("error", err.Error()))
			return nil
		}
		history = h
	}
	// A scheduled upgrade that already has its own item is not listed twice.
	scheduled := map[string]bool{}
	for _, it := range rt.upgradeScheduleAttentionItems(r, abilities) {
		scheduled[it.Params["target"]] = true
	}
	if a, ok := rt.failedUpgradeAttempt(r, history); ok {
		if scheduled[a.ToVersion] {
			return nil
		}
		reason, _, _ := strings.Cut(a.Error, "\n")
		if runes := []rune(reason); len(runes) > selfUpgradeReasonLimit {
			reason = string(runes[:selfUpgradeReasonLimit])
		}
		return []attention.Item{feedItem(attention.Warning, attention.KindSelfUpgradeFailed, a.ToVersion,
			"upgrade to "+a.ToVersion+" did not complete at step "+a.FailedStep+": "+reason,
			map[string]string{"target": a.ToVersion, "reason": reason, "attempt": a.ID})}
	}
	for _, e := range history {
		// Newest first, so an upgrade seen before a rollback settles it.
		if e.Kind == upgradehistory.KindUpgraded {
			return nil
		}
		if e.Kind != upgradehistory.KindRolledBack {
			continue
		}
		if e.Acknowledged() || scheduled[e.FromVersion] {
			return nil
		}
		return []attention.Item{feedItem(attention.Warning, attention.KindSelfUpgradeFailed, e.FromVersion,
			"Levelrail went back from "+e.FromVersion+" to "+e.ToVersion,
			map[string]string{"target": e.FromVersion, "history": e.ID})}
	}
	return nil
}

// failedUpgradeAttempt returns the newest attempt when it failed and nothing since settled it.
func (rt *Router) failedUpgradeAttempt(r *http.Request, history []store.UpgradeHistoryEntry) (store.SelfUpgradeAttempt, bool) {
	var none store.SelfUpgradeAttempt
	if rt.selfUpgrade == nil {
		return none, false
	}
	rows, err := rt.selfUpgrade.store.ListSelfUpgradeAttempts(r.Context(), 1)
	if err != nil {
		rt.logger.Warn("api: attention feed: list upgrade attempts failed", slog.String("error", err.Error()))
		return none, false
	}
	if len(rows) == 0 {
		return none, false
	}
	a := rows[0]
	// A rollback without a failed step is one the operator asked for.
	if a.FailedStep == "" || (a.Outcome != selfupgrade.OutcomeFailed && a.Outcome != selfupgrade.OutcomeRolledBack) {
		return none, false
	}
	started, err := time.Parse(time.RFC3339Nano, a.StartedAt)
	if err != nil {
		return a, true
	}
	for _, e := range history {
		if e.OccurredAt.Before(started) {
			continue
		}
		if e.Kind == upgradehistory.KindUpgraded && e.ToVersion != a.FromVersion && e.Method != upgradehistory.MethodSelfUpgrade {
			return none, false
		}
		if e.Kind == upgradehistory.KindRolledBack && e.Acknowledged() {
			return none, false
		}
	}
	return a, true
}
