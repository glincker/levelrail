package pipeline

import (
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// TargetApps returns the literal app or service names the definition's
// deploy, promote, rollback, and notify steps act on, excluding the
// pipeline's own app. Validation guarantees these are literals.
func TargetApps(def *Definition, ownApp string) []string {
	set := map[string]bool{}
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			if !slices.Contains([]string{KindDeploy, KindPromote, KindRollback, KindNotify, KindRunJob}, s.Kind()) {
				continue
			}
			for _, k := range []string{"service", "from", "to", "app"} {
				if v := s.With[k]; v != "" && v != ownApp {
					set[v] = true
				}
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// deployTarget is the app whose running version a step changes, "" for any
// other step. Unlike TargetApps it leaves out apps a step only notifies or reads.
func deployTarget(s Step, ownApp string) string {
	switch s.Kind() {
	case KindDeploy, KindRollback:
		return firstNonEmpty(s.With["service"], ownApp)
	case KindPromote:
		return s.With["to"]
	}
	return ""
}

// DeployTargets returns the apps def's deploy, promote and rollback steps
// change, the pipeline's own app included.
func DeployTargets(def *Definition, ownApp string) []string {
	var out []string
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			if app := deployTarget(s, ownApp); app != "" {
				out = append(out, app)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// RanDeploy is a deploy, promote or rollback step a run already executed.
type RanDeploy struct {
	App        string
	Start, End time.Time
}

// RanDeploys lists the deploys jobs of a run executed, so they are not taken
// for someone else's. A step with no recorded end is left out.
func RanDeploys(def *Definition, ownApp string, jobs []store.PipelineJob) []RanDeploy {
	var out []RanDeploy
	for _, row := range jobs {
		name := baseJobName(row.Key)
		job := def.Jobs[name]
		if job == nil {
			continue
		}
		plan := planSteps(def, name, job)
		for _, s := range row.Steps {
			if s.Index < 0 || s.Index >= len(plan) || plan[s.Index].Def < 0 || s.StartedAt == nil || s.FinishedAt == nil {
				continue
			}
			steps := job.Steps
			if plan[s.Index].Finally {
				steps = job.Finally
			}
			if app := deployTarget(steps[plan[s.Index].Def], ownApp); app != "" {
				out = append(out, RanDeploy{App: app, Start: *s.StartedAt, End: *s.FinishedAt})
			}
		}
	}
	return out
}

// Privileged names what a definition's steps act on with more than deploy access.
type Privileged struct {
	// JobApps are the apps run-job steps execute commands on.
	JobApps []string
	// Databases are the ones backup steps dump.
	Databases []string
	// ReleaseApps are the apps whose repository release steps write to.
	ReleaseApps []string
}

// Empty reports whether no step needs more than deploy access.
func (p Privileged) Empty() bool {
	return len(p.JobApps)+len(p.Databases)+len(p.ReleaseApps) == 0
}

// PrivilegedSteps returns what def's run-job, backup and release steps act on.
func PrivilegedSteps(def *Definition, ownApp string) Privileged {
	var p Privileged
	for _, job := range def.Jobs {
		for _, s := range job.AllSteps() {
			switch s.Kind() {
			case KindRunJob:
				p.JobApps = append(p.JobApps, firstNonEmpty(s.With["app"], ownApp))
			case KindBackup:
				p.Databases = append(p.Databases, s.With["database"])
			case KindRelease:
				p.ReleaseApps = append(p.ReleaseApps, ownApp)
			}
		}
	}
	for _, names := range []*[]string{&p.JobApps, &p.Databases, &p.ReleaseApps} {
		slices.Sort(*names)
		*names = slices.Compact(*names)
	}
	return p
}
