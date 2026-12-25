package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/upgrade"
)

const (
	runningWorkCheckCode = "running_work"
	auditActionAnyway    = "upgrade.anyway"
	runningWorkUnread    = "the list of running work could not be read"
)

// A row older than this process, in a table no restart settles, was left by an earlier one.
var processStartedAt = time.Now().UTC().Truncate(time.Second)

type runningWorkStore interface {
	ListRunningWork(ctx context.Context) ([]store.RunningWork, error)
}

// runningWork returns the work a restart would end and the work that goes on after it.
func (rt *Router) runningWork(ctx context.Context) (ends, resumes []store.RunningWork, err error) {
	// ref: dccbe950926d
	st, ok := rt.apps.(runningWorkStore)
	if !ok {
		return nil, nil, nil
	}
	rows, err := st.ListRunningWork(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list running work: %w", err)
	}
	maxAge := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyUpgradeRunningWorkMaxAge)
	for _, w := range rows {
		if w.Resumes {
			resumes = append(resumes, w)
			continue
		}
		// A cut off restore that was taken up again keeps its old row time.
		if w.Kind == store.RunningRestore && w.App != "" {
			if run := rt.interruptedRunOf(w.App); run != nil && run.State == interruptedRunRunning {
				w.StartedAt = run.StartedAt
			}
		}
		started, perr := time.Parse(time.RFC3339, w.StartedAt)
		if perr != nil || (!w.SettledAtBoot && started.Before(processStartedAt)) || (maxAge > 0 && time.Since(started) > maxAge) {
			continue
		}
		ends = append(ends, w)
	}
	sort.SliceStable(ends, func(i, j int) bool { return ends[i].StartedAt < ends[j].StartedAt })
	return ends, resumes, nil
}

// runningWorkKey names one piece of work without saying what it is, for a confirmation.
func runningWorkKey(w store.RunningWork) string {
	sum := sha256.Sum256([]byte(w.Kind + "\x00" + w.ID))
	return hex.EncodeToString(sum[:8])
}

// runningWorkSummary counts by kind and never names an app, because every reader of the preflight sees it.
func runningWorkSummary(items []store.RunningWork) string {
	count := map[string]int{}
	for _, w := range items {
		count[w.Kind]++
	}
	kinds := make([]string, 0, len(count))
	for k := range count {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	parts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		parts = append(parts, fmt.Sprintf("%d %s", count[k], strings.ReplaceAll(k, "_", " ")))
	}
	return "work is running that a restart would end (" + strings.Join(parts, ", ") + ")"
}

// runningWorkCheck is the preflight line for running work; ok is false when nothing holds the upgrade.
func (rt *Router) runningWorkCheck(ctx context.Context) (upgrade.Check, bool) {
	msg := rt.upgradeHoldReason(ctx)
	if msg == "" {
		return upgrade.Check{}, false
	}
	return upgrade.Check{
		Code: runningWorkCheckCode, Name: "Running work", Status: upgrade.StatusFail, Retryable: true, Message: msg,
		Protects: "Restores, copies, backups and moves are not cut off by the restart.",
		Hint:     "Upgrade when it is done, or upgrade anyway if the release cannot wait.",
	}, true
}

// upgradeHoldReason is why the restart should wait now, or "".
func (rt *Router) upgradeHoldReason(ctx context.Context) string {
	ends, _, err := rt.runningWork(ctx)
	if err != nil {
		rt.logger.Warn("api: read running work failed", slog.String("error", err.Error()))
		return runningWorkUnread
	}
	if len(ends) == 0 {
		return ""
	}
	return runningWorkSummary(ends)
}

type runningWorkItem struct {
	Kind string `json:"kind"`
	// ResourceType is app or database.
	ResourceType string `json:"resource_type"`
	Name         string `json:"name"`
	StartedAt    string `json:"started_at"`
	// Resumes is true for work that goes on after the restart.
	Resumes bool `json:"resumes,omitempty"`
}

type runningWorkResource struct {
	Items []runningWorkItem `json:"items"`
	// Hidden counts work that would end on something the caller may not see.
	Hidden int `json:"hidden"`
	// Keys confirms an upgrade anyway: one per piece of work that would end.
	Keys []string `json:"keys"`
}

func (rt *Router) runningWorkView(r *http.Request, ends, resumes []store.RunningWork) runningWorkResource {
	out := runningWorkResource{Items: []runningWorkItem{}, Keys: []string{}}
	add := func(w store.RunningWork) {
		item := runningWorkItem{Kind: w.Kind, ResourceType: "app", Name: w.App, StartedAt: w.StartedAt, Resumes: w.Resumes}
		ref := appRef(w.App)
		if w.App == "" {
			item.ResourceType, item.Name, ref = "database", w.Database, databaseRef(w.Database)
		}
		denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{ref})
		switch {
		case err == nil && denied == nil:
			out.Items = append(out.Items, item)
		case !w.Resumes:
			out.Hidden++
		}
	}
	for _, w := range ends {
		out.Keys = append(out.Keys, runningWorkKey(w))
		add(w)
	}
	for _, w := range resumes {
		add(w)
	}
	return out
}

// handleGetRunningWork lists the restores, copies, backups, imports and moves that are running, so a person can see what an upgrade would cut off.
// Work on apps and databases the caller may not read is only counted.
//
// Route: GET /api/v1/updates/running-work.
func (rt *Router) handleGetRunningWork(w http.ResponseWriter, r *http.Request) {
	ends, resumes, err := rt.runningWork(r.Context())
	if err != nil {
		rt.internalError(w, "api: list running work failed", err)
		return
	}
	writeJSON(w, http.StatusOK, rt.runningWorkView(r, ends, resumes))
}

// allowRunningWork refuses a start that would cut off work the person did not confirm, and writes the answer itself.
func (rt *Router) allowRunningWork(w http.ResponseWriter, r *http.Request, anyway bool, confirmed []string) bool {
	ends, _, err := rt.runningWork(r.Context())
	if err != nil {
		rt.logger.Error("api: read running work failed", slog.String("error", err.Error()))
		if anyway {
			return true
		}
		writeError(w, http.StatusConflict, runningWorkUnread+", so it is not known what the restart would end")
		return false
	}
	if len(ends) == 0 {
		return true
	}
	unconfirmed := slices.ContainsFunc(ends, func(item store.RunningWork) bool {
		return !slices.Contains(confirmed, runningWorkKey(item))
	})
	if anyway && !unconfirmed {
		rt.auditUpgradeEvent(r.Context(), r, auditActionAnyway, "upgrade anyway: "+runningWorkSummary(ends))
		rt.logger.Warn("api: upgrade started over running work", slog.String("work", runningWorkSummary(ends)))
		return true
	}
	writeJSON(w, http.StatusConflict, map[string]any{
		"error":        runningWorkSummary(ends) + ". Upgrade when it is done, or upgrade anyway and confirm what is cut off",
		"running_work": rt.runningWorkView(r, ends, nil),
	})
	return false
}
