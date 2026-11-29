package runview

import (
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// BuildStage is the slice of a build stage the view needs; callers convert
// from the trace type so this package stays free of its dependents.
type BuildStage struct {
	Stage       string
	Status      string
	StartedAt   time.Time
	EndedAt     *time.Time
	DurationMS  int64
	CacheState  string
	MissStep    string
	MissCause   string
	Vertices    int
	CachedCount int
}

// FromDeploy maps a deploy attempt and its build stages to the shared shape.
// nodeID and why describe where the build ran and may be empty.
func FromDeploy(a store.DeployAttempt, stages []BuildStage, nodeID, why string, now time.Time) Run {
	started := a.StartedAt
	out := Run{
		Kind: KindDeploy, ID: a.ID, App: a.ServiceName, Status: a.Status,
		StartedAt: &started, EndedAt: a.FinishedAt, DurationMS: durationMS(&started, a.FinishedAt, now),
		Stages: make([]Stage, 0, len(stages)),
	}
	prev := ""
	for _, s := range stages {
		st := Stage{
			Key: s.Stage, Name: s.Stage, Status: s.Status, Needs: []string{}, StartedAt: timePtr(s.StartedAt),
			EndedAt: s.EndedAt, DurationMS: s.DurationMS, Steps: []Step{},
			Cache: Cache{State: cacheState(s.CacheState), MissStep: s.MissStep, MissCause: s.MissCause, Vertices: s.Vertices, Cached: s.CachedCount},
		}
		if prev != "" {
			st.Needs = []string{prev}
		}
		if nodeID != "" {
			st.Node = &Node{ID: nodeID, Why: why}
		}
		prev = s.Stage
		out.Stages = append(out.Stages, st)
	}
	return out
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func cacheState(s string) string {
	switch s {
	case CacheHit, CachePartial, CacheMiss:
		return s
	}
	return CacheUnknown
}
