package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/runview"
	"github.com/glincker/levelrail/internal/store"
)

// Typed pipeline stream events. Log lines stay the unnamed default message
// so clients that only read lines keep working; these named events are
// additive and carry no SSE id, so Last-Event-ID still tracks log ids.
const (
	evStatus = "status"
	evStage  = "stage"
	evCache  = "cache"
)

// pipelineStatusEvent reports a run, job or step status change.
type pipelineStatusEvent struct {
	Scope  string `json:"scope"`
	Job    string `json:"job,omitempty"`
	Step   *int   `json:"step,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// pipelineStageEvent reports a job (stage) change with its timing and node.
type pipelineStageEvent struct {
	Job        string     `json:"job"`
	Name       string     `json:"name"`
	StageName  string     `json:"stage,omitempty"`
	Status     string     `json:"status"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	Node       string     `json:"node,omitempty"`
	NodeWhy    string     `json:"node_why,omitempty"`
}

// pipelineCacheEvent reports a known cache outcome for a job.
type pipelineCacheEvent struct {
	Job   string        `json:"job"`
	Cache runview.Cache `json:"cache"`
}

// pipelineEventState remembers what was last sent so only changes go out.
type pipelineEventState struct {
	job   string
	run   string
	state map[string]string
}

func newPipelineEventState(job string) *pipelineEventState {
	return &pipelineEventState{job: job, state: map[string]string{}}
}

// write emits events for every run, job and step whose status changed since the last call.
// Text comes from the shared view, which already masks it like stored log lines.
func (e *pipelineEventState) write(w io.Writer, run store.PipelineRun, jobs []store.PipelineJob) {
	view := runview.FromPipeline(run, jobs, time.Now())
	if e.changed("run", run.Status+"|"+view.Reason) {
		emitEvent(w, evStatus, pipelineStatusEvent{Scope: "run", Status: view.Status, Reason: view.Reason})
	}
	for _, st := range view.Stages {
		if e.job != "" && st.Key != e.job {
			continue
		}
		if e.changed("job:"+st.Key, st.Status+"|"+st.Reason) {
			emitEvent(w, evStatus, pipelineStatusEvent{Scope: "job", Job: st.Key, Status: st.Status, Reason: st.Reason})
			ev := pipelineStageEvent{Job: st.Key, Name: st.Name, StageName: st.StageName, Status: st.Status, StartedAt: st.StartedAt, EndedAt: st.EndedAt, DurationMS: st.DurationMS}
			if st.Node != nil {
				ev.Node, ev.NodeWhy = st.Node.ID, st.Node.Why
			}
			emitEvent(w, evStage, ev)
			if st.Cache.State != runview.CacheUnknown && store.IsPipelineTerminal(st.Status) {
				emitEvent(w, evCache, pipelineCacheEvent{Job: st.Key, Cache: st.Cache})
			}
		}
		for _, s := range st.Steps {
			if e.changed(fmt.Sprintf("step:%s:%d", st.Key, s.Index), s.Status+"|"+s.Reason) {
				idx := s.Index
				emitEvent(w, evStatus, pipelineStatusEvent{Scope: "step", Job: st.Key, Step: &idx, Status: s.Status, Reason: s.Reason})
			}
		}
	}
}

func (e *pipelineEventState) changed(key, val string) bool {
	if e.state[key] == val {
		return false
	}
	e.state[key] = val
	return true
}

func emitEvent(w io.Writer, name string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
}

// pipelineStreamPoll reads the live poll interval, clamped so a bad seed cannot spin or stall.
func (rt *Router) pipelineStreamPoll(ctx context.Context) time.Duration {
	d := rt.changesSettings().Duration(ctx, runtimesettings.KeyPipelineStreamPoll)
	if d < runtimesettings.PipelineStreamPollFloor || d > runtimesettings.PipelineStreamPollCeil {
		return runtimesettings.PipelineStreamPollDefault
	}
	return d
}
