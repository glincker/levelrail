// Package runview is the one run, stage, step shape that deploys and
// pipelines both map to, so a single viewer can render either.
package runview

import "time"

// Kinds of run a view can describe.
const (
	KindPipeline = "pipeline"
	KindDeploy   = "deploy"
)

// Cache states. Unknown never means miss.
const (
	CacheHit     = "hit"
	CachePartial = "partial"
	CacheMiss    = "miss"
	CacheUnknown = "unknown"
)

// Run is one pipeline run or one deploy attempt.
type Run struct {
	Kind       string     `json:"kind"`
	ID         string     `json:"id"`
	App        string     `json:"app"`
	Name       string     `json:"name,omitempty"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	Stages     []Stage    `json:"stages"`
}

// Stage is a pipeline job or a build stage.
type Stage struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	// StageName is the pipeline stage group the job belongs to, empty without stages.
	StageName  string            `json:"stage,omitempty"`
	Status     string            `json:"status"`
	Reason     string            `json:"reason,omitempty"`
	Needs      []string          `json:"needs"`
	Matrix     map[string]string `json:"matrix,omitempty"`
	StartedAt  *time.Time        `json:"started_at,omitempty"`
	EndedAt    *time.Time        `json:"ended_at,omitempty"`
	DurationMS int64             `json:"duration_ms"`
	Cache      Cache             `json:"cache"`
	Node       *Node             `json:"node,omitempty"`
	Steps      []Step            `json:"steps"`
}

// Step is one step of a pipeline job.
type Step struct {
	Index      int        `json:"index"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind,omitempty"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	DurationMS int64      `json:"duration_ms"`
}

// Cache is the cache outcome of a stage.
type Cache struct {
	State     string `json:"state"`
	Key       string `json:"key,omitempty"`
	MissStep  string `json:"miss_step,omitempty"`
	MissCause string `json:"miss_cause,omitempty"`
	Vertices  int    `json:"vertices,omitempty"`
	Cached    int    `json:"cached,omitempty"`
}

// Node is where a stage ran and, when known, why it was placed there.
type Node struct {
	ID  string `json:"id"`
	Why string `json:"why,omitempty"`
}

func durationMS(start, end *time.Time, now time.Time) int64 {
	if start == nil {
		return 0
	}
	e := now
	if end != nil {
		e = *end
	}
	if e.Before(*start) {
		return 0
	}
	return e.Sub(*start).Milliseconds()
}
