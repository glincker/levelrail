package pipeline

import (
	"slices"
	"sort"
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
