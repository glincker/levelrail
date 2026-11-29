package runview

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// FromPipeline maps a stored pipeline run and its jobs to the shared shape.
// Each job becomes a stage; free text is masked before it leaves the store.
func FromPipeline(run store.PipelineRun, jobs []store.PipelineJob, now time.Time) Run {
	out := Run{
		Kind: KindPipeline, ID: run.ID, App: run.AppName, Status: run.Status,
		Reason: secretmask.Mask(run.Reason), StartedAt: run.StartedAt, EndedAt: run.FinishedAt,
		DurationMS: durationMS(run.StartedAt, run.FinishedAt, now), Stages: make([]Stage, 0, len(jobs)),
	}
	for _, j := range jobs {
		out.Stages = append(out.Stages, pipelineStage(j, now))
	}
	return out
}

func pipelineStage(j store.PipelineJob, now time.Time) Stage {
	st := Stage{
		Key: j.Key, Name: secretmask.Mask(j.DisplayName), StageName: j.Stage, Status: j.Status, Reason: secretmask.Mask(j.Reason),
		StartedAt: j.StartedAt, EndedAt: j.FinishedAt, DurationMS: durationMS(j.StartedAt, j.FinishedAt, now),
		Cache: Cache{State: CacheUnknown}, Steps: make([]Step, 0, len(j.Steps)),
	}
	if st.Name == "" {
		st.Name = j.Key
	}
	st.Cache = pipelineCache(j.CacheJSON)
	_ = json.Unmarshal([]byte(j.NeedsJSON), &st.Needs)
	if st.Needs == nil {
		st.Needs = []string{}
	}
	_ = json.Unmarshal([]byte(j.MatrixJSON), &st.Matrix)
	why, placed := strings.CutPrefix(j.Reason, store.PipelinePlacedPrefix)
	switch {
	case j.NodeID != "":
		st.Node = &Node{ID: j.NodeID}
	case placed:
		st.Node = &Node{ID: "local"}
	}
	if st.Node != nil && placed {
		st.Node.Why = secretmask.Mask(why)
	}
	for _, s := range j.Steps {
		st.Steps = append(st.Steps, Step{
			Index: s.Index, Name: secretmask.Mask(s.Name), Kind: s.Kind, Status: s.Status, Reason: secretmask.Mask(s.Reason),
			ExitCode: s.ExitCode, StartedAt: s.StartedAt, EndedAt: s.FinishedAt, DurationMS: durationMS(s.StartedAt, s.FinishedAt, now),
		})
	}
	return st
}

// pipelineCache decodes a job's stored step cache outcome. Anything missing or
// malformed stays unknown, never a miss.
func pipelineCache(raw string) Cache {
	c := Cache{State: CacheUnknown}
	if raw == "" || json.Unmarshal([]byte(raw), &c) != nil {
		return Cache{State: CacheUnknown}
	}
	c.State = cacheState(c.State)
	c.MissCause = secretmask.Mask(c.MissCause)
	c.MissStep = secretmask.Mask(c.MissStep)
	return c
}
