package localrun

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// memStore keeps one run in memory so the server's engine can drive it.
type memStore struct {
	mu        sync.Mutex
	run       store.PipelineRun
	jobs      []store.PipelineJob
	artifacts []store.PipelineArtifact
	onLine    func(store.PipelineLogLine)
}

var (
	_ pipeline.Store         = (*memStore)(nil)
	_ pipeline.ArtifactIndex = (*memStore)(nil)
)

func (s *memStore) GetPipeline(context.Context, string) (store.Pipeline, error) {
	return store.Pipeline{ID: s.run.PipelineID, AppName: s.run.AppName}, nil
}

func (s *memStore) ListPipelines(context.Context, string) ([]store.Pipeline, error) {
	return nil, nil
}

func (s *memStore) CreatePipelineRun(_ context.Context, r store.PipelineRun) (store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.Number, r.Status = 1, store.PipelineStatusQueued
	s.run = r
	return r, nil
}

func (s *memStore) GetPipelineRun(context.Context, string) (store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.run, nil
}

func (s *memStore) ListActivePipelineRuns(context.Context) ([]store.PipelineRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if store.IsPipelineTerminal(s.run.Status) {
		return nil, nil
	}
	return []store.PipelineRun{s.run}, nil
}

func (s *memStore) ListPipelineRunsInGroup(context.Context, string) ([]store.PipelineRun, error) {
	return nil, nil
}

func (s *memStore) SetPipelineRunStatus(_ context.Context, _, status, reason string, started, finished *time.Time) error {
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

func (s *memStore) RequestPipelineRunCancel(context.Context, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run.CancelRequested = true
	return nil
}

func (s *memStore) CreatePipelineJobs(_ context.Context, jobs []store.PipelineJob) error {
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

func (s *memStore) ListPipelineJobs(context.Context, string) ([]store.PipelineJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.jobs)
	for i := range out {
		out[i].Steps = slices.Clone(out[i].Steps)
	}
	return out, nil
}

func (s *memStore) job(id string, fn func(*store.PipelineJob)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			fn(&s.jobs[i])
		}
	}
	return nil
}

func (s *memStore) SetPipelineJobStatus(_ context.Context, id, status, reason, nodeID string, attempt int, started, finished *time.Time) error {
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

func (s *memStore) SetPipelineJobMainPhase(_ context.Context, id, status, reason string) error {
	return s.job(id, func(j *store.PipelineJob) { j.MainStatus, j.MainReason = status, reason })
}

func (s *memStore) SetPipelineJobOutputs(_ context.Context, id, outputsJSON string) error {
	return s.job(id, func(j *store.PipelineJob) { j.OutputsJSON = outputsJSON })
}

func (s *memStore) SetPipelineStepStatus(_ context.Context, jobID string, idx int, status, reason string, exitCode *int, attempt int, _, _ *time.Time) error {
	return s.job(jobID, func(j *store.PipelineJob) {
		for i := range j.Steps {
			if j.Steps[i].Index == idx {
				j.Steps[i].Status, j.Steps[i].Reason, j.Steps[i].ExitCode, j.Steps[i].Attempt = status, reason, exitCode, attempt
			}
		}
	})
}

func (s *memStore) AppendPipelineLogs(_ context.Context, lines []store.PipelineLogLine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range lines {
		s.onLine(l)
	}
	return nil
}

func (s *memStore) CreatePipelineApproval(context.Context, store.PipelineApproval) error {
	return nil
}

func (s *memStore) ListPipelineApprovals(context.Context, string) ([]store.PipelineApproval, error) {
	return nil, nil
}

func (s *memStore) PrunePipelineRuns(context.Context, int) (int64, error) { return 0, nil }

func (s *memStore) AddPipelineTriggerLog(context.Context, store.PipelineTriggerLog) error {
	return nil
}

func (s *memStore) DecidePipelineRunHold(context.Context, string, bool, string, time.Time) (bool, error) {
	return false, nil
}

func (s *memStore) SavePipelineArtifact(_ context.Context, a store.PipelineArtifact) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.artifacts = append(s.artifacts, a)
	return nil
}

func (s *memStore) ListPipelineArtifacts(context.Context, string) ([]store.PipelineArtifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.artifacts), nil
}

func (s *memStore) ListExpiredPipelineArtifacts(context.Context, time.Time) ([]store.PipelineArtifact, error) {
	return nil, nil
}

func (s *memStore) DeletePipelineArtifact(context.Context, string) error { return nil }
