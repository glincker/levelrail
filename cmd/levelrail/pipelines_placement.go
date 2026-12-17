package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/core"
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
		if req.LocalOnly {
			if ok && policy.ControlPlane == build.ControlPlaneNever {
				return pipeline.Placement{}, errors.New("services run only on the control plane's own node, and build placement keeps jobs off it")
			}
			if err := localSlotWait(ctx, source, req, rs, loads, slots); err != nil {
				return pipeline.Placement{}, err
			}
			return pipeline.Placement{Reason: "control plane: the job declares services"}, nil
		}
		nodes, err := source(ctx)
		if err != nil {
			return pipeline.Placement{}, fmt.Errorf("list build nodes: %w", err)
		}
		pool := build.FilterPipelineNodes(nodes, req.RunsOn, req.Isolated)
		if pool.Missing != "" {
			return pipeline.Placement{}, errors.New("no node matches: " + pool.Missing)
		}
		if !ok && !pool.Required {
			return pipeline.Placement{Reason: "control plane: build placement is not configured"}, nil
		}
		nodes = pool.Nodes
		if pool.Required {
			// No control plane fallback: a job with a requirement waits for a matching node.
			policy.ControlPlane = build.ControlPlaneNever
		}
		if req.Fork && !rs.Bool(ctx, runtimesettings.KeyPipelineForkControlPlane) {
			nodes = slices.DeleteFunc(nodes, func(n build.NodeInfo) bool { return n.Local })
		}
		nodes = pipelineSlots(ctx, nodes, req, rs, loads, slots)
		q := build.Query{App: req.App, WarmNodes: warmNodes(ctx, db, req)}
		d := build.PlacePipelineJob(nodes, q, policy)
		if pool.Required && d.Node == "" {
			return pipeline.Placement{}, &pipeline.WaitError{Reason: "no matching build node can take this job now (" + d.Reason + ")"}
		}
		if d.Kind == build.FallbackControlPlaneBlocked {
			return pipeline.Placement{}, errors.New(d.Reason)
		}
		return pipeline.Placement{NodeID: d.Node, Reason: d.Reason}, nil
	}
}

// localSlotWait holds a control plane only job while the control plane's build slots are all taken.
func localSlotWait(ctx context.Context, source build.NodeSource, req pipeline.PlacementRequest, rs *runtimesettings.Service, loads func() []build.NodeLoad, slots func(context.Context) int) error {
	nodes, err := source(ctx)
	if err != nil {
		return fmt.Errorf("list build nodes: %w", err)
	}
	nodes = slices.DeleteFunc(nodes, func(n build.NodeInfo) bool { return !n.Local })
	for _, n := range pipelineSlots(ctx, nodes, req, rs, loads, slots) {
		if n.SlotsTotal > 0 && n.SlotsUsed+n.Waiting >= n.SlotsTotal {
			return &pipeline.WaitError{Reason: fmt.Sprintf("the control plane has no free job slot (%d of %d taken)", n.SlotsUsed+n.Waiting, n.SlotsTotal)}
		}
	}
	return nil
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

// pipelinePoolCheck checks a job's node, named or placed, against the pool labels. A read error refuses it.
func pipelinePoolCheck(db *store.DB) func(context.Context, string, bool) error {
	return func(ctx context.Context, nodeID string, isolated bool) error {
		labels, err := db.ListNodeLabels(ctx)
		if err != nil {
			return fmt.Errorf("check node pool: %w", err)
		}
		return build.CheckPipelineNode(labels, nodeID, isolated)
	}
}

// pipelineQueueOrder shares contended nodes fairly: runs of different projects take turns.
func pipelineQueueOrder(db *store.DB) func(context.Context, []store.PipelineRun) []store.PipelineRun {
	return func(ctx context.Context, runs []store.PipelineRun) []store.PipelineRun {
		projects := map[string]string{}
		entries := make([]core.QueueEntry, len(runs))
		byID := make(map[string]store.PipelineRun, len(runs))
		for i, r := range runs {
			g, seen := projects[r.AppName]
			if !seen && store.IsReservedPipelineOwner(r.AppName) {
				_, g = store.ParsePipelineOwner(r.AppName)
				projects[r.AppName] = g
			} else if !seen {
				if svc, err := db.GetDesiredService(ctx, r.AppName); err == nil && svc != nil {
					g = svc.ProjectID
				}
				projects[r.AppName] = g
			}
			entries[i] = core.QueueEntry{ID: r.ID, Group: g}
			byID[r.ID] = r
		}
		ids := core.OrderQueue(ctx, entries)
		out := make([]store.PipelineRun, 0, len(ids))
		for _, id := range ids {
			out = append(out, byID[id])
		}
		return out
	}
}
