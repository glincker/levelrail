package api

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

type requiredCheck struct {
	Name     string `json:"name"`
	Pipeline string `json:"pipeline"`
	// Job is "" for the run level check.
	Job string `json:"job,omitempty"`
}

type requiredChecksResponse struct {
	Checks   []requiredCheck `json:"checks"`
	Warnings []string        `json:"warnings"`
}

// handleListPipelineRequiredChecks handles GET /api/v1/apps/{name}/pipeline-checks.
func (rt *Router) handleListPipelineRequiredChecks(w http.ResponseWriter, r *http.Request) {
	// ref: 378b3be749fa
	if !rt.pipelinesReady(w) {
		return
	}
	app := r.PathValue("name")
	pipes, err := rt.pipelineStore.ListPipelines(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: list required checks failed", err)
		return
	}
	out := requiredChecksResponse{Checks: []requiredCheck{}, Warnings: []string{}}
	for _, p := range pipes {
		if !p.Enabled {
			continue
		}
		def, issues := pipeline.Validate([]byte(p.YAML))
		if len(issues) > 0 {
			out.Warnings = append(out.Warnings, fmt.Sprintf("pipeline %q is invalid, so its checks are not listed", p.Name))
			continue
		}
		if !def.ReportsStatus() || (def.On.PullRequest == nil && def.On.MergeGroup == nil) {
			continue
		}
		keys, err := definitionJobKeys(def)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("pipeline %q: job names could not be expanded", p.Name))
			continue
		}
		base := rt.pipelineContext(p.Name)
		out.Checks = append(out.Checks, requiredCheck{Name: base, Pipeline: p.Name})
		for _, k := range keys {
			out.Checks = append(out.Checks, requiredCheck{Name: base + " / " + k, Pipeline: p.Name, Job: k})
		}
		gone, err := rt.vanishedJobKeys(r, app, p, keys)
		if err != nil {
			rt.internalError(w, "api: list required checks: run history failed", err)
			return
		}
		for _, k := range gone {
			out.Warnings = append(out.Warnings, fmt.Sprintf("check %q was reported by the latest run but the current definition no longer produces it; update branch protection if it is required", base+" / "+k))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func definitionJobKeys(def *pipeline.Definition) ([]string, error) {
	var keys []string
	for name, j := range def.Jobs {
		combos, err := j.Matrix.Expand()
		if err != nil {
			return nil, err
		}
		for _, c := range combos {
			keys = append(keys, pipeline.ComboKey(name, c))
		}
	}
	slices.Sort(keys)
	return keys, nil
}

// vanishedJobKeys compares the newest run that has jobs with the current names.
func (rt *Router) vanishedJobKeys(r *http.Request, app string, p store.Pipeline, current []string) ([]string, error) {
	runs, err := rt.pipelineStore.ListPipelineRuns(r.Context(), app, p.ID, 1)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	jobs, err := rt.pipelineStore.ListPipelineJobs(r.Context(), runs[0].ID)
	if err != nil {
		return nil, err
	}
	var gone []string
	for _, j := range jobs {
		if !slices.Contains(current, j.Key) {
			gone = append(gone, j.Key)
		}
	}
	slices.Sort(gone)
	return gone, nil
}
