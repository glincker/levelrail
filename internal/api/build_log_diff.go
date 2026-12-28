package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

type buildLogDiffStage struct {
	Stage      string `json:"stage"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	CacheAfter string `json:"cache_after,omitempty"`
}

type buildLogDiffResponse struct {
	BuildID       string             `json:"build_id"`
	AgainstID     string             `json:"against_id"`
	AgainstCommit string             `json:"against_commit,omitempty"`
	FirstStage    *buildLogDiffStage `json:"first_divergent_stage,omitempty"`
	build.LogDiff
}

var errBuildLogUnavailable = errors.New("build log storage is not configured on this control plane")

// buildLogLines is the masked log of one attempt: live lines while it runs,
// the stored log once it finished.
func (rt *Router) buildLogLines(ctx context.Context, a *store.DeployAttempt) ([]string, error) {
	// ref: 82d08d1caa9b
	var out []string
	if a.FinishedAt == nil {
		if rt.deployRecorder == nil {
			return nil, errBuildLogUnavailable
		}
		lines, _, unsubscribe, ok := rt.deployRecorder.Snapshot(a.ID)
		if ok {
			unsubscribe()
		}
		for _, ev := range lines {
			out = append(out, secretmask.Mask(stripLogEscapes(ev.Line)))
		}
		return out, nil
	}
	if rt.deployLogStore == nil {
		return nil, errBuildLogUnavailable
	}
	entries, err := rt.deployLogStore.QueryDeployLog(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		out = append(out, secretmask.Mask(stripLogEscapes(e.Message)))
	}
	return out, nil
}

// firstDivergentStage is the earliest stage whose outcome differs, or that
// rebuilt where the good build was cached.
func firstDivergentStage(good, bad []deploytrace.StageView) *buildLogDiffStage {
	before := map[string]deploytrace.StageView{}
	for _, s := range good {
		before[s.Stage] = s
	}
	for _, s := range bad {
		g, ok := before[s.Stage]
		if !ok || g.Status != s.Status || (g.CacheState == "hit" && s.CacheState == "miss") {
			return &buildLogDiffStage{Stage: s.Stage, Before: g.Status, After: s.Status, CacheAfter: s.CacheState}
		}
	}
	return nil
}

// handleGetBuildLogDiff compares a build log with an earlier build.
// handleGetBuildLogDiff handles GET /api/v1/apps/{name}/builds/{id}/log-diff:
// this build's log against ?against=ID, by default the last good build before it.
func (rt *Router) handleGetBuildLogDiff(w http.ResponseWriter, r *http.Request) {
	attempt, ok := rt.loadStageAttempt(w, withDeployID(r))
	if !ok {
		return
	}
	var good store.DeployAttempt
	if id := r.URL.Query().Get("against"); id != "" {
		other, err := rt.deployAttempts.GetDeployAttempt(r.Context(), id)
		if errors.Is(err, store.ErrDeployAttemptNotFound) || (err == nil && other.ServiceName != attempt.ServiceName) {
			writeError(w, http.StatusNotFound, "build to compare against not found")
			return
		}
		if err != nil {
			rt.internalError(w, "api: build log diff: load attempt failed", err, slog.String("deploy_id", id))
			return
		}
		good = *other
	} else if good, ok = rt.lastGoodAttempt(r.Context(), *attempt); !ok {
		writeError(w, http.StatusNotFound, "no earlier successful build of this app to compare against")
		return
	}
	var logs [2][]string
	for i, a := range []*store.DeployAttempt{&good, attempt} {
		lines, err := rt.buildLogLines(r.Context(), a)
		if errors.Is(err, errBuildLogUnavailable) {
			writeError(w, http.StatusNotImplemented, err.Error())
			return
		}
		if err != nil {
			rt.internalError(w, "api: build log diff: read log failed", err, slog.String("deploy_id", a.ID))
			return
		}
		if len(lines) == 0 {
			writeError(w, http.StatusConflict, "build "+a.ID+" has no stored log to compare")
			return
		}
		logs[i] = lines
	}
	writeJSON(w, http.StatusOK, buildLogDiffResponse{
		BuildID: attempt.ID, AgainstID: good.ID, AgainstCommit: good.CommitSHA,
		FirstStage: firstDivergentStage(
			deploytrace.StagesFromRows(rt.traceRows(r.Context(), good.ID)),
			deploytrace.StagesFromRows(rt.traceRows(r.Context(), attempt.ID))),
		LogDiff: build.DiffLogs(logs[0], logs[1]),
	})
}
