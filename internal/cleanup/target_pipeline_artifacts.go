package cleanup

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// TargetPipelineArtifacts is the id of the pipeline artifact retention target.
const TargetPipelineArtifacts = "deploys.pipeline_artifacts"

// ArtifactRef is one stored pipeline artifact as retention sees it.
type ArtifactRef struct {
	ID, RunID, ProjectID, StoragePath string
	Size                              int64
	CreatedAt                         time.Time
}

// ArtifactLimit is one project's own limits; 0 means no limit on that axis.
type ArtifactLimit struct{ KeepRuns, KeepDays int }

// PipelineArtifactSource is the artifact index and archive store. A nil source skips the target.
type PipelineArtifactSource interface {
	// Artifacts returns every artifact, newest first.
	Artifacts(ctx context.Context) ([]ArtifactRef, error)
	// Limits returns the per-project overrides keyed by project id.
	Limits(ctx context.Context) (map[string]ArtifactLimit, error)
	Remove(ctx context.Context, a ArtifactRef) error
}

// PlanArtifactPrune picks the artifacts to remove. Per project the newest keepRuns runs stay and so does anything
// younger than keepDays; a project's own limit replaces the default on that axis. A project that
// ends up with no limit keeps everything.
func PlanArtifactPrune(all []ArtifactRef, own map[string]ArtifactLimit, defRuns, defDays int, now time.Time) []ArtifactRef {
	// ref: fc5bfa12601c
	byProject := map[string][]ArtifactRef{}
	for _, a := range all {
		byProject[a.ProjectID] = append(byProject[a.ProjectID], a)
	}
	projects := make([]string, 0, len(byProject))
	for p := range byProject {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	var drop []ArtifactRef
	for _, p := range projects {
		runs, days := defRuns, defDays
		if l, ok := own[p]; ok {
			runs, days = l.KeepRuns, l.KeepDays
		}
		if runs <= 0 && days <= 0 {
			continue
		}
		rank := map[string]int{}
		items := byProject[p]
		sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
		for _, a := range items {
			if _, seen := rank[a.RunID]; !seen {
				rank[a.RunID] = len(rank) + 1
			}
			tooMany := runs > 0 && rank[a.RunID] > runs
			tooOld := days > 0 && now.Sub(a.CreatedAt) > time.Duration(days)*24*time.Hour
			if tooMany || tooOld {
				drop = append(drop, a)
			}
		}
	}
	return drop
}

type pipelineArtifactTarget struct {
	meta Meta
	src  PipelineArtifactSource
	set  Settings
	now  func() time.Time
}

// PipelineArtifactTarget builds the target for a source; the pipeline engine starts after the other
// targets are registered, so it registers this one itself.
func PipelineArtifactTarget(src PipelineArtifactSource, set Settings) Target {
	return pipelineArtifactTargets(BuiltinDeps{PipelineArtifacts: src, Settings: set, Now: time.Now})[0]
}

func pipelineArtifactTargets(d BuiltinDeps) []Target {
	m := baseMeta(TargetPipelineArtifacts, CategoryDeploys, "Pipeline artifacts",
		"Artifacts of older pipeline runs beyond the newest N runs per project, or older than N days. A project can set its own limits.", runtimesettings.KeyArtifactKeepRuns)
	m.Origin, m.Destructive, m.Floor, m.Presets = OriginNew, true, 0, []int{5, 10, 20, 50}
	m.RunsAtZero = true
	return []Target{&pipelineArtifactTarget{meta: m, src: d.PipelineArtifacts, set: d.Settings, now: d.Now}}
}

func (t *pipelineArtifactTarget) Meta() Meta { return t.meta }

func (t *pipelineArtifactTarget) Measure(ctx context.Context) (Usage, error) {
	all, err := t.src.Artifacts(ctx)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{Rows: int64(len(all))}
	for _, a := range all {
		u.Bytes += a.Size
		if u.Oldest == nil || a.CreatedAt.Before(*u.Oldest) {
			c := a.CreatedAt
			u.Oldest = &c
		}
	}
	return u, nil
}

// plan reads the limits and returns what a run would remove; keepRuns is the global default passed by the center.
func (t *pipelineArtifactTarget) plan(ctx context.Context, keepRuns int) ([]ArtifactRef, error) {
	all, err := t.src.Artifacts(ctx)
	if err != nil {
		return nil, err
	}
	own, err := t.src.Limits(ctx)
	if err != nil {
		return nil, err
	}
	days := 0
	if t.set != nil {
		days = t.set.Int(ctx, runtimesettings.KeyArtifactKeepDays)
	}
	return PlanArtifactPrune(all, own, keepRuns, days, t.now()), nil
}

func (t *pipelineArtifactTarget) Preview(ctx context.Context, keepRuns int) (Impact, error) {
	p, err := t.plan(ctx, keepRuns)
	if err != nil {
		return Impact{}, err
	}
	var imp Impact
	for _, a := range p {
		imp.Rows++
		imp.Bytes += a.Size
	}
	return imp, nil
}

func (t *pipelineArtifactTarget) Run(ctx context.Context, keepRuns int, opts RunOptions) Result {
	p, err := t.plan(ctx, keepRuns)
	if err != nil {
		return Result{Err: fmt.Errorf("cleanup: %s: %w", t.meta.ID, err)}
	}
	var res Result
	for _, a := range p {
		if opts.MaxRows > 0 && res.Rows >= opts.MaxRows {
			res.More = true
			return res
		}
		if !opts.DryRun {
			if err := t.src.Remove(ctx, a); err != nil {
				res.Err = fmt.Errorf("cleanup: %s: remove %s: %w", t.meta.ID, a.ID, err)
				return res
			}
		}
		res.Rows++
		res.Bytes += a.Size
	}
	return res
}
