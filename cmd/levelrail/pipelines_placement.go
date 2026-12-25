package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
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
		nodes, err := source(ctx)
		if err != nil {
			return pipeline.Placement{}, fmt.Errorf("list build nodes: %w", err)
		}
		pool := build.FilterPipelineNodes(nodes, req.RunsOn, req.Isolated)
		if pool.Missing != "" {
			return pipeline.Placement{}, errors.New("no node matches: " + pool.Missing)
		}
		nodes = pool.Nodes
		tooOld := ""
		if req.Services {
			nodes, tooOld = serviceNodes(nodes, func(id string) error { return nodeServicesSupported(agentRegistry, id) })
		}
		if !ok && !pool.Required {
			return onControlPlane(ctx, nodes, req, rs, loads, slots, "control plane: build placement is not configured")
		}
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
			return pipeline.Placement{}, &pipeline.WaitError{Reason: "no matching build node can take this job now (" + d.Reason + ")" + tooOld}
		}
		if d.Kind == build.FallbackControlPlaneBlocked {
			return pipeline.Placement{}, errors.New(d.Reason + tooOld)
		}
		if d.Node == "" {
			return onControlPlane(ctx, nodes, req, rs, loads, slots, d.Reason+tooOld)
		}
		return pipeline.Placement{NodeID: d.Node, Reason: d.Reason}, nil
	}
}

// onControlPlane places a job there. One with services waits while every build slot is taken, since
// its containers would compete with the apps.
func onControlPlane(ctx context.Context, nodes []build.NodeInfo, req pipeline.PlacementRequest, rs *runtimesettings.Service, loads func() []build.NodeLoad, slots func(context.Context) int, reason string) (pipeline.Placement, error) {
	if !req.Services {
		return pipeline.Placement{Reason: reason}, nil
	}
	for _, n := range pipelineSlots(ctx, nodes, req, rs, loads, slots) {
		if n.Local && n.SlotsTotal > 0 && n.SlotsUsed+n.Waiting >= n.SlotsTotal {
			return pipeline.Placement{}, &pipeline.WaitError{Reason: fmt.Sprintf("the control plane has no free job slot (%d of %d taken)", n.SlotsUsed+n.Waiting, n.SlotsTotal)}
		}
	}
	return pipeline.Placement{Reason: reason}, nil
}

// serviceNodes drops connected servers whose agent cannot run services and names them in a note.
func serviceNodes(nodes []build.NodeInfo, supported func(id string) error) ([]build.NodeInfo, string) {
	var old []string
	kept := make([]build.NodeInfo, 0, len(nodes))
	for _, n := range nodes {
		if !n.Local && n.Online && supported(n.ID) != nil {
			old = append(old, n.Name)
			continue
		}
		kept = append(kept, n)
	}
	if len(old) == 0 {
		return kept, ""
	}
	return kept, "; update the agent on " + strings.Join(old, ", ") + " to run service containers there"
}

// remoteTailBatches bounds how much log history is read to find the last lines of a service.
const remoteTailBatches = 10

var errOldServiceAgent = errors.New("the agent on this job's server is too old to run service containers, update it from the server page")

// nodeServices runs a job's service containers on another server through its agent.
type nodeServices struct {
	docker.Runtime
	instanceID string
}

var (
	_ pipeline.ServiceRuntime = nodeServices{}
	_ pipeline.ServiceSupport = nodeServices{}
)

func nodeServicesSupported(registry *agent.Registry, nodeID string) error {
	rt, err := registry.Get(nodeID)
	if err != nil {
		return err
	}
	if s, ok := rt.(interface{ PipelineServicesSupported() bool }); !ok || !s.PipelineServicesSupported() {
		return errOldServiceAgent
	}
	return nil
}

func pipelineNodeServices(registry *agent.Registry, instanceID string) func(string) (pipeline.ServiceRuntime, error) {
	return func(nodeID string) (pipeline.ServiceRuntime, error) {
		rt, err := registry.Get(nodeID)
		if err != nil {
			return nil, fmt.Errorf("server unavailable: %w", err)
		}
		return nodeServices{Runtime: rt, instanceID: instanceID}, nil
	}
}

// connectedNodes lists the servers whose agent is connected now.
func connectedNodes(db *store.DB, registry *agent.Registry) func(context.Context) []string {
	return func(ctx context.Context) []string {
		nodes, err := db.ListNodes(ctx)
		if err != nil {
			return nil
		}
		var out []string
		for _, n := range nodes {
			if _, err := registry.Get(n.ID); err == nil {
				out = append(out, n.ID)
			}
		}
		return out
	}
}

// ServicesSupported implements pipeline.ServiceSupport. Without an instance id nothing could be
// cleaned up safely after a disconnect, so services are refused.
func (n nodeServices) ServicesSupported() error {
	if n.instanceID == "" {
		return errors.New("services on another server need this control plane's instance id, which could not be read")
	}
	if s, ok := n.Runtime.(interface{ PipelineServicesSupported() bool }); !ok || !s.PipelineServicesSupported() {
		return errOldServiceAgent
	}
	return nil
}

func (n nodeServices) RemoveWithVolumes(ctx context.Context, id string, force bool) error {
	r, ok := n.Runtime.(docker.AnonVolumeRemover)
	if !ok {
		return n.Remove(ctx, id, force)
	}
	return r.RemoveWithVolumes(ctx, id, force)
}

func (n nodeServices) EnsureLabeledNetwork(ctx context.Context, name string, labels map[string]string) (string, error) {
	l, ok := n.Runtime.(docker.LabeledNetworkEnsurer)
	if !ok {
		return n.EnsureNetwork(ctx, name)
	}
	return l.EnsureLabeledNetwork(ctx, name, labels)
}

// InspectByName adds the image health status, which the agent reports only in container details.
func (n nodeServices) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	state, err := n.Runtime.InspectByName(ctx, name)
	if err != nil || state == nil || !state.Running {
		return state, err
	}
	in, ok := n.Runtime.(docker.ContainerDetailInspector)
	if !ok {
		return nil, docker.ErrDetailUnsupported
	}
	details, err := in.InspectContainerDetails(ctx, docker.DetailQuery{
		NamePrefix: name, LabelKey: spec.InstanceLabelKey, LabelValue: n.instanceID, IDs: []string{state.ID}, SkipImageDigests: true,
	})
	if err != nil {
		return nil, fmt.Errorf("read health: %w", err)
	}
	if len(details) != 1 {
		return nil, errors.New("the server did not report the health of this container")
	}
	// Docker reports "none" for an image without a health check.
	if h := details[0].Health; h != nil && h.Status != "none" {
		state.Health = h.Status
	}
	return state, nil
}

// TailLogs reads forward in the agent's batches, oldest first, and keeps the last lines.
func (n nodeServices) TailLogs(ctx context.Context, name string, lines int) (string, error) {
	r, ok := n.Runtime.(docker.LogReader)
	if !ok {
		return "", agent.ErrLogsUnsupported
	}
	var tail []string
	var since time.Time
	for range remoteTailBatches {
		got := 0
		out, errs := r.Logs(ctx, name, false, since)
		for l := range out {
			got++
			since = l.Timestamp.Add(time.Nanosecond)
			if tail = append(tail, l.Message); len(tail) > lines {
				tail = tail[1:]
			}
		}
		if err := <-errs; err != nil {
			return strings.Join(tail, "\n"), fmt.Errorf("read service log: %w", err)
		}
		if got == 0 {
			break
		}
	}
	return strings.Join(tail, "\n"), nil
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
