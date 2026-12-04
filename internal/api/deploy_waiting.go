package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

const deploySupersededWaiting = "superseded: a newer deploy replaced this one while it was still waiting to build"

// buildWaiting reports the limiter entry of a running attempt whose build has not started.
func (rt *Router) buildWaiting(a store.DeployAttempt) (build.ActiveBuild, bool) {
	// ref: e5a7fdb12e84
	if a.Status != store.DeployAttemptStatusRunning {
		return build.ActiveBuild{}, false
	}
	if reason, ok := rt.reaper.waitReason(a.ID); ok {
		return build.ActiveBuild{AttemptID: a.ID, WaitReason: reason}, true
	}
	if reason, ok := build.PullWaiting(a.ID); ok {
		return build.ActiveBuild{AttemptID: a.ID, WaitReason: reason}, true
	}
	var waiting build.ActiveBuild
	found := false
	for _, b := range rt.activeBuilds() {
		if !buildOf(b, a) {
			continue
		}
		if b.Phase == build.ActiveBuilding {
			return build.ActiveBuild{}, false
		}
		if !found && b.WaitReason != "" {
			waiting, found = b, true
		}
	}
	return waiting, found
}

// buildOf matches by attempt id, or by tag for builds that carry none. Never by name.
func buildOf(b build.ActiveBuild, a store.DeployAttempt) bool {
	if b.AttemptID != "" {
		return b.AttemptID == a.ID
	}
	return a.Image != "" && b.Tag == a.Image
}

// supersedeWaiting retires running deploys of name still waiting to build, under the same opt in
// and branch rule as queued ones. A row moves only when its goroutine can really be stopped.
func (rt *Router) supersedeWaiting(ctx context.Context, name, newID, branch string) {
	if !rt.cancelsSuperseded(ctx, name, branch) {
		return
	}
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		rt.logger.Warn("api: deploy queue: list running for supersede failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	for _, old := range running {
		oldBranch := old.Branch
		if oldBranch == "" {
			oldBranch = queuedBranch(old)
		}
		if old.ID == newID || old.ServiceName != name || oldBranch != branch {
			continue
		}
		if _, waiting := rt.buildWaiting(old); !waiting || !rt.cancels.Stop(old.ID, supersededByPrefix+newID) {
			continue
		}
		rt.finishSupersededWaiting(ctx, old.ID, newID)
	}
}

const supersededByPrefix = "superseded by "

// finishSupersededWaiting is shared with the canceled goroutine, so whichever lands first records the same outcome.
func (rt *Router) finishSupersededWaiting(ctx context.Context, id, newID string) {
	if _, err := rt.deploySafety.FinishRunningDeployAttempt(ctx, id, store.DeployAttemptStatusSuperseded, time.Now(), deploySupersededWaiting+" ("+newID+")"); err != nil {
		rt.logger.Warn("api: deploy queue: supersede waiting failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
}

// markWaitingRows flags running rows whose build has not started yet.
func (rt *Router) markWaitingRows(rows []buildRow) {
	for i, r := range rows {
		b, ok := rt.buildWaiting(store.DeployAttempt{ID: r.ID, Status: r.Status, ServiceName: r.App, Image: r.Image})
		if ok {
			rows[i].Waiting, rows[i].WaitReason = true, b.WaitReason
		}
	}
}

// pendingCommit reports whether name already has an unfinished deploy of sha.
func (rt *Router) pendingCommit(ctx context.Context, name, sha string) (bool, error) {
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		return false, err
	}
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range append(running, queued...) {
		if a.ServiceName == name && a.CommitSHA == sha {
			return true, nil
		}
	}
	return false, nil
}
