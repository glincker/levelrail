package pipeline

import (
	"fmt"
	"slices"
	"sort"
)

// StageGraphVersion is the first definition version with a strict stage graph.
// Version 1 files keep the looser stage handling they always had.
const StageGraphVersion = 2

// StrictStages reports whether the definition opted into the stage graph.
func (d *Definition) StrictStages() bool { return d.Version >= StageGraphVersion }

// stageGraphIssues checks a version 2 definition: stages are required, every
// job sits in a listed stage, no stage is empty, and no job waits on a later stage.
func stageGraphIssues(def *Definition, names []string, add func(path, msg string)) {
	if len(def.Stages) == 0 {
		add("stages", "version 2 requires a stages list")
		return
	}
	used := map[string]bool{}
	for _, key := range names {
		job := def.Jobs[key]
		jp := "jobs." + key
		if job.Stage == "" {
			add(jp+".stage", fmt.Sprintf("job %q has no stage (version 2 requires every job to name one of: %v)", key, def.Stages))
			continue
		}
		used[job.Stage] = true
		si := slices.Index(def.Stages, job.Stage)
		if si < 0 {
			continue
		}
		for i, n := range job.Needs {
			nj := def.Jobs[n]
			if nj == nil || n == key {
				continue
			}
			if ni := slices.Index(def.Stages, nj.Stage); ni > si {
				add(fmt.Sprintf("%s.needs.%d", jp, i), fmt.Sprintf("job %q in stage %q cannot need %q in later stage %q", key, job.Stage, n, nj.Stage))
			}
		}
	}
	for i, st := range def.Stages {
		if !used[st] {
			add(fmt.Sprintf("stages.%d", i), fmt.Sprintf("stage %q has no jobs", st))
		}
	}
}

// StageJobs lists the job names in each stage, in stage order, for display.
func StageJobs(def *Definition) map[string][]string {
	out := map[string][]string{}
	for name, j := range def.Jobs {
		if j.Stage != "" {
			out[j.Stage] = append(out[j.Stage], name)
		}
	}
	for _, v := range out {
		sort.Strings(v)
	}
	return out
}
