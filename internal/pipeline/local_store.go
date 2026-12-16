package pipeline

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// localStore keeps one run in memory so the server's engine can drive it.
type localStore struct {
	mu        sync.Mutex
	run       store.PipelineRun
	jobs      []store.PipelineJob
	artifacts []store.PipelineArtifact
	onLine    func(store.PipelineLogLine)
}

var (
	_ Store         = (*localStore)(nil)
	_ ArtifactIndex = (*localStore)(nil)
)

func (s *localStore) GetPipeline(context.Context, string) (store.Pipeline, error) {
	// ref: 39464489f03a
	return store.Pipeline{ID: s.run.PipelineID, AppName: s.run.AppName}, nil
}

func (s *localStore) ListPipelines(context.Context, string) ([]store.Pipeline, error) {
	return nil, nil
}

func (s *localStore) CreatePipelineRun(_ context.Context, r store.PipelineRun) (store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.Number, r.Status = 1, store.PipelineStatusQueued
	s.run = r
	return r, nil
}

func (s *localStore) GetPipelineRun(context.Context, string) (store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run, nil
}

func (s *localStore) ListActivePipelineRuns(context.Context) ([]store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if store.IsPipelineTerminal(s.run.Status) {
		return nil, nil
	}
	return []store.PipelineRun{s.run}, nil
}

func (s *localStore) ListPipelineRunsInGroup(context.Context, string) ([]store.PipelineRun, error) {
	return nil, nil
}

func (s *localStore) SetPipelineRunStatus(_ context.Context, _, status, reason string, started, finished *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run.Status, s.run.Reason = status, reason
	if started != nil {
		s.run.StartedAt = started
	}
	if finished != nil {
		s.run.FinishedAt = finished
	}
	return nil
}

func (s *localStore) RequestPipelineRunCancel(context.Context, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run.CancelRequested = true
	return nil
}

func (s *localStore) CreatePipelineJobs(_ context.Context, jobs []store.PipelineJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range jobs {
		j.Steps = slices.Clone(j.Steps)
		for i := range j.Steps {
			j.Steps[i].Status = store.PipelineStatusPending
		}
		s.jobs = append(s.jobs, j)
	}
	return nil
}

func (s *localStore) ListPipelineJobs(context.Context, string) ([]store.PipelineJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.jobs)
	for i := range out {
		out[i].Steps = slices.Clone(out[i].Steps)
	}
	return out, nil
}

func (s *localStore) job(id string, fn func(*store.PipelineJob)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			fn(&s.jobs[i])
		}
	}
	return nil
}

func (s *localStore) SetPipelineJobStatus(_ context.Context, id, status, reason, nodeID string, attempt int, started, finished *time.Time) error {
	return s.job(id, func(j *store.PipelineJob) {
		j.Status, j.Reason, j.Attempt = status, reason, attempt
		if nodeID != "" {
			j.NodeID = nodeID
		}
		if started != nil {
			j.StartedAt = started
		}
		if finished != nil {
			j.FinishedAt = finished
		}
	})
}

func (s *localStore) SetPipelineJobMainPhase(_ context.Context, id, status, reason string) error {
	return s.job(id, func(j *store.PipelineJob) { j.MainStatus, j.MainReason = status, reason })
}

func (s *localStore) SetPipelineJobOutputs(_ context.Context, id, outputsJSON string) error {
	return s.job(id, func(j *store.PipelineJob) { j.OutputsJSON = outputsJSON })
}

func (s *localStore) SetPipelineStepStatus(_ context.Context, jobID string, idx int, status, reason string, exitCode *int, attempt int, _, _ *time.Time) error {
	return s.job(jobID, func(j *store.PipelineJob) {
		for i := range j.Steps {
			if j.Steps[i].Index == idx {
				j.Steps[i].Status, j.Steps[i].Reason, j.Steps[i].ExitCode, j.Steps[i].Attempt = status, reason, exitCode, attempt
			}
		}
	})
}

func (s *localStore) AppendPipelineLogs(_ context.Context, lines []store.PipelineLogLine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range lines {
		s.onLine(l)
	}
	return nil
}

func (s *localStore) CreatePipelineApproval(context.Context, store.PipelineApproval) error {
	return nil
}

func (s *localStore) ListPipelineApprovals(context.Context, string) ([]store.PipelineApproval, error) {
	return nil, nil
}

func (s *localStore) PrunePipelineRuns(context.Context, int) (int64, error) { return 0, nil }

func (s *localStore) AddPipelineTriggerLog(context.Context, store.PipelineTriggerLog) error {
	return nil
}

func (s *localStore) DecidePipelineRunHold(context.Context, string, bool, string, time.Time) (bool, error) {
	return false, nil
}

func (s *localStore) SavePipelineArtifact(_ context.Context, a store.PipelineArtifact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.artifacts = append(s.artifacts, a)
	return nil
}

func (s *localStore) ListPipelineArtifacts(context.Context, string) ([]store.PipelineArtifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.artifacts), nil
}

func (s *localStore) ListExpiredPipelineArtifacts(context.Context, time.Time) ([]store.PipelineArtifact, error) {
	return nil, nil
}

func (s *localStore) DeletePipelineArtifact(context.Context, string) error { return nil }

// LastAlertPipelineRunAt reports none: a local run is never started by an alert.
func (s *localStore) LastAlertPipelineRunAt(context.Context, string, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}
