package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// maxRestoreRows bounds how far back one firing episode is read after a restart.
const maxRestoreRows = 500

type episodeStore interface {
	FiringEpisode(ctx context.Context, ruleID, resourceID string) ([]HistoryEntry, error)
}

// FiringEpisode returns the fired history rows of a rule since it last resolved, newest first.
func (db *DB) FiringEpisode(ctx context.Context, ruleID, resourceID string) ([]HistoryEntry, error) {
	// ref: d59f4df2d8f4
	rows, err := db.QueryContext(ctx, `
		SELECT app, event, outcome, detail, silence_id FROM alert_history
		WHERE rule_id = ? AND resource_id = ? AND event IN (?, ?)
		ORDER BY at DESC, rowid DESC LIMIT ?`, ruleID, resourceID, EventFired, EventResolved, maxRestoreRows)
	if err != nil {
		return nil, fmt.Errorf("alerting: read firing episode of rule %q: %w", ruleID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []HistoryEntry
	for rows.Next() {
		e := HistoryEntry{RuleID: ruleID, ResourceID: resourceID}
		if err := rows.Scan(&e.App, &e.Event, &e.Outcome, &e.Detail, &e.SilenceID); err != nil {
			return nil, fmt.Errorf("alerting: scan firing episode of rule %q: %w", ruleID, err)
		}
		if e.Event == EventResolved {
			break
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate firing episode of rule %q: %w", ruleID, err)
	}
	return out, nil
}

// stillOwed is true for a row whose notice never got out: it was held, or its release failed.
func stillOwed(e HistoryEntry) bool {
	switch e.Outcome {
	case OutcomeSilenced, OutcomeQuiet, OutcomeInhibited:
		return true
	case OutcomeFailed, OutcomeRateLimited:
		return strings.HasPrefix(e.Detail, releasedDetail)
	default:
		return false
	}
}

// restoreHeld puts back the held notification of a rule that was firing before a restart. Held
// alerts live in memory, and maintenance is exactly when the server restarts.
func (n *NoiseControl) restoreHeld(ctx context.Context, prev, next Rule, now time.Time) {
	src, ok := n.store.(episodeStore)
	if !ok || !prev.Firing {
		return
	}
	n.mu.Lock()
	known := n.restored[prev.ID]
	if _, held := n.suppressed[prev.ID]; held {
		known = true
	}
	n.mu.Unlock()
	if known {
		return
	}
	rows, err := src.FiringEpisode(ctx, prev.ID, prev.ResourceID)
	if err != nil {
		n.logger.Warn("alerting: restore held alert failed, retrying on the next tick", slog.String("rule_id", prev.ID), slog.String("error", err.Error()))
		return
	}
	sup, seen, owed := heldFromHistory(rows, prev, next, now, n.cfg.FlapWindow)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.restored[prev.ID] = true
	if len(seen) > 0 && n.seen[prev.ID] == nil {
		n.seen[prev.ID] = seen
	}
	if owed {
		n.suppressed[prev.ID] = sup
	}
}

func heldFromHistory(rows []HistoryEntry, prev, next Rule, now time.Time, forget time.Duration) (sup suppression, seen map[string]time.Time, owed bool) {
	base := prev
	base.Subject = ""
	shared := len(next.firing) > 0
	for _, e := range rows {
		shared = shared || (e.App != base.App() && e.App != strings.TrimPrefix(base.ResourceID, "service:")) || appsFromDetail(e.Detail) != nil
	}
	sup = suppression{ev: Event{Rule: next}, outcome: OutcomeSilenced}
	seen = map[string]time.Time{}
	// Restart counts begin at zero, so a told app is not gone until a full restart window was watched.
	if forget <= 0 {
		forget = DefaultFlapWindow
	}
	told := now.Add(max(0, prev.RestartWindow-forget))
	if shared {
		sup.waiting = map[string]heldApp{}
	}
	for _, e := range rows {
		if e.Outcome == OutcomeFlapping || e.Outcome == OutcomeSkipped {
			continue
		}
		if !shared {
			sup.outcome, sup.silenceID = e.Outcome, e.SilenceID
			return sup, nil, stillOwed(e)
		}
		if !stillOwed(e) {
			if (e.Outcome == OutcomeFailed || e.Outcome == OutcomeRateLimited) && !strings.HasPrefix(e.Detail, partialDetail) {
				continue // Reached nobody, so an older row decides.
			}
			sup.told = true
		}
		names := appsFromDetail(e.Detail)
		if names == nil {
			// A row from before apps were listed: it covers what fires now, or the one app it names.
			names = appNames(next.firing)
			if e.App != "" && e.App != prev.ResourceID {
				names = []string{e.App}
			}
		}
		for _, app := range names {
			_, waiting := sup.waiting[app]
			if _, done := seen[app]; done || waiting {
				continue
			}
			if stillOwed(e) {
				sup.waiting[app] = heldApp{app: app, outcome: e.Outcome, silenceID: e.SilenceID, detail: e.Detail}
			} else {
				seen[app] = told
			}
		}
	}
	return sup, seen, len(sup.waiting) > 0
}
