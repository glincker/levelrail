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
	for _, b := range rt.activeBuilds() {
		if (b.Tag == a.Image || b.App == a.ServiceName) && b.Phase != build.ActiveBuilding && b.WaitReason != "" {
			return b, true
		}
	}
	return build.ActiveBuild{}, false
}

// supersedeWaiting retires running deploys of name that are still waiting to build, since newID
// replaces them. A build that has started is never touched here.
func (rt *Router) supersedeWaiting(ctx context.Context, name, newID, branch string) {
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		rt.logger.Warn("api: deploy queue: list running for supersede failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	for _, old := range running {
		if old.ID == newID || old.ServiceName != name || (branch != "" && old.Branch != "" && old.Branch != branch) {
			continue
		}
		if _, waiting := rt.buildWaiting(old); !waiting {
			continue
		}
		moved, err := rt.deploySafety.FinishRunningDeployAttempt(ctx, old.ID, store.DeployAttemptStatusSuperseded, time.Now(), deploySupersededWaiting+" ("+newID+")")
		if err != nil {
			rt.logger.Warn("api: deploy queue: supersede waiting failed", slog.String("attempt_id", old.ID), slog.String("error", err.Error()))
			continue
		}
		if moved {
			rt.cancels.Cancel(old.ID, "superseded by "+newID)
		}
	}
}

// markWaitingRows flags running rows whose build has not started yet.
func (rt *Router) markWaitingRows(rows []buildRow) {
	for i, r := range rows {
		b, ok := rt.buildWaiting(store.DeployAttempt{Status: r.Status, ServiceName: r.App, Image: r.Image})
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
