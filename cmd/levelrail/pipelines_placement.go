package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// warmHistory is how many recent runs of a pipeline are read to find nodes that ran a job before.
const warmHistory = 5

// pipelinePlacer places jobs that name no node through the build placement order.
// loads is optional and supplies the app build slot usage for shared slot mode.
func pipelinePlacer(db *store.DB, agentRegistry *agent.Registry, hostReports *agent.HostReportStore, rs *runtimesettings.Service, loads func() []build.NodeLoad, slots func(context.Context) int) pipeline.Placer {
	source := buildRunnerNodeSource(db, agentRegistry, hostReports)
	return func(ctx context.Context, req pipeline.PlacementRequest) (pipeline.Placement, error) {
		policy, ok := build.CurrentRunnerPolicy(ctx)
		if !ok {
			return pipeline.Placement{Reason: "control plane: build placement is not configured"}, nil
		}
		nodes, err := source(ctx)
		if err != nil {
			return pipeline.Placement{}, fmt.Errorf("list build nodes: %w", err)
		}
		if req.Fork && !rs.Bool(ctx, runtimesettings.KeyPipelineForkControlPlane) {
			nodes = slices.DeleteFunc(nodes, func(n build.NodeInfo) bool { return n.Local })
		}
		nodes = pipelineSlots(ctx, nodes, req, rs, loads, slots)
		q := build.Query{App: req.App, WarmNodes: warmNodes(ctx, db, req)}
		d := build.PlacePipelineJob(nodes, q, policy)
		if d.Kind == build.FallbackControlPlaneBlocked {
			return pipeline.Placement{}, errors.New(d.Reason)
		}
		return pipeline.Placement{NodeID: d.Node, Reason: d.Reason}, nil
	}
}

// pipelineSlots applies build slot usage when slots are shared, otherwise this engine's own job counts.
func pipelineSlots(ctx context.Context, nodes []build.NodeInfo, req pipeline.PlacementRequest, rs *runtimesettings.Service, loads func() []build.NodeLoad, slots func(context.Context) int) []build.NodeInfo {
	total := 0
	if slots != nil {
		total = slots(ctx)
	}
	if rs.Bool(ctx, runtimesettings.KeyPipelinePlacementSharedSlots) {
		var l []build.NodeLoad
		if loads != nil {
			l = loads()
		}
		return build.ApplyLoad(nodes, l, total)
	}
	own := make([]build.NodeLoad, 0, len(req.Active))
	for id, n := range req.Active {
		own = append(own, build.NodeLoad{Node: id, Running: n, Limit: total})
	}
	return build.ApplyLoad(nodes, own, total)
}

// warmNodes lists nodes that finished this job in a recent run, since they hold its checkout and layers.
func warmNodes(ctx context.Context, db *store.DB, req pipeline.PlacementRequest) map[string]bool {
	runs, err := db.ListPipelineRuns(ctx, req.App, req.PipelineID, warmHistory)
	if err != nil {
		return nil
	}
	warm := map[string]bool{}
	for _, r := range runs {
		jobs, err := db.ListPipelineJobs(ctx, r.ID)
		if err != nil {
			continue
		}
		for _, j := range jobs {
			if j.Key == req.JobKey && j.NodeID != "" && j.Status == store.PipelineStatusSucceeded {
				warm[j.NodeID] = true
			}
		}
	}
	return warm
}
