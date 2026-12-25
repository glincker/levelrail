package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"maps"

	"github.com/glincker/levelrail/internal/store"
)

// PlacementRequest describes one job that has no node of its own.
type PlacementRequest struct {
	App        string
	PipelineID string
	JobKey     string
	// Untrusted marks a run from a pull request or one held for approval.
	Untrusted bool
	// Fork marks a pull request from another repository.
	Fork bool
	// Isolated marks a run without secrets; it decides the node pool.
	Isolated bool
	// RunsOn is the node labels the job requires; an empty value means any.
	RunsOn map[string]string
	// Services marks a job that starts service containers, which older servers cannot run.
	Services bool
	// Active counts the pipeline jobs this engine runs per node ("" is the control plane).
	Active map[string]int
}

// Placement is where a job runs. NodeID "" is the control plane.
type Placement struct {
	NodeID string
	Reason string
}

// Placer chooses a node for a job without one. An error fails the job with its message.
type Placer func(ctx context.Context, req PlacementRequest) (Placement, error)

func untrustedRun(run store.PipelineRun) bool {
	return PullRequestRun(run) || run.HoldState != "" || run.Isolation != ""
}

// place picks a node for j when the definition names none. A named node is never touched.
func (e *Engine) place(ctx context.Context, run store.PipelineRun, j store.PipelineJob, jd *Job) (store.PipelineJob, error) {
	if j.NodeID != "" || j.Status != store.PipelineStatusPending {
		return j, nil
	}
	hasServices := len(jd.Services) > 0
	if hasServices && run.Isolation != "" {
		return j, errServicesUntrusted
	}
	want, err := ParseRunsOn(jd.RunsOn)
	if err != nil {
		return j, err
	}
	if e.cfg.Placer == nil {
		if len(want) > 0 {
			return j, errRunsOnUnplaced
		}
		return j, e.refuseNode(ctx, run, "")
	}
	e.mu.Lock()
	active := maps.Clone(e.nodeJobs)
	e.mu.Unlock()
	pl, err := e.cfg.Placer(ctx, PlacementRequest{
		App: run.AppName, PipelineID: run.PipelineID, JobKey: j.Key, Untrusted: untrustedRun(run), Fork: forkRun(run),
		Isolated: run.Isolation != "", RunsOn: want, Active: active, Services: hasServices,
	})
	if err != nil {
		return j, err
	}
	if err := e.refuseServices(run, jd, pl.NodeID); err != nil {
		return j, err
	}
	if err := e.refuseNode(ctx, run, pl.NodeID); err != nil {
		return j, err
	}
	j.NodeID = pl.NodeID
	j.Reason = store.PipelinePlacedPrefix + pl.Reason
	return j, nil
}

func (e *Engine) trackNode(nodeID string, delta int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.nodeJobs == nil {
		e.nodeJobs = map[string]int{}
	}
	e.nodeJobs[nodeID] += delta
	if e.nodeJobs[nodeID] <= 0 {
		delete(e.nodeJobs, nodeID)
	}
}

// failPlacement ends a job the placement refused, with the reason a user can act on.
func (e *Engine) failPlacement(ctx context.Context, j store.PipelineJob, cause error) {
	now := e.cfg.Now()
	if err := e.cfg.Store.SetPipelineJobStatus(ctx, j.ID, store.PipelineStatusFailed, "placement: "+cause.Error(), "", j.Attempt, nil, &now); err != nil {
		e.cfg.Logger.Warn("pipeline: record placement failure failed", slog.String("job_id", j.ID), slog.String("error", err.Error()))
	}
}

func placedLine(reason string) string {
	return fmt.Sprintf("node placement: %s", reason[len(store.PipelinePlacedPrefix):])
}
