package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// fixRequestLogTail is how many output lines of the failing step a fix request carries.
	fixRequestLogTail = 80
	// fixRequestDefinitionMax caps the pipeline definition copied into a fix request, in bytes.
	fixRequestDefinitionMax = 64 << 10
)

// pipelineFixRequestStore is the optional store surface for fix requests.
type pipelineFixRequestStore interface {
	SavePipelineFixRequest(ctx context.Context, runID, body string) error
	GetPipelineFixRequest(ctx context.Context, runID string) (string, error)
}

// pipelineFixRequest is the context an agent needs to propose a change for a
// failed run. It holds no secret values: log lines are already masked.
type pipelineFixRequest struct {
	RunID      string         `json:"run_id"`
	App        string         `json:"app"`
	Pipeline   string         `json:"pipeline"`
	Number     int            `json:"number"`
	Ref        string         `json:"ref,omitempty"`
	CommitSHA  string         `json:"commit_sha,omitempty"`
	Job        string         `json:"job,omitempty"`
	Step       string         `json:"step,omitempty"`
	ExitCode   *int           `json:"exit_code,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	LogTail    []string       `json:"log_tail"`
	Definition string         `json:"definition"`
	Known      []pipeline.Fix `json:"known_fixes"`
	CreatedAt  string         `json:"created_at"`
}

func (rt *Router) fixRequestStore(w http.ResponseWriter) (pipelineFixRequestStore, bool) {
	// ref: 30178c0f6349
	fs, ok := rt.pipelineStore.(pipelineFixRequestStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "fix requests are not available on this control plane")
	}
	return fs, ok
}

// buildFixRequest assembles the request from the run, its first failed job and step, and the known-fix matcher.
func (rt *Router) buildFixRequest(ctx context.Context, run store.PipelineRun) (pipelineFixRequest, error) {
	req := pipelineFixRequest{
		RunID: run.ID, App: run.AppName, Number: run.Number, Ref: run.Ref, CommitSHA: run.CommitSHA,
		LogTail: []string{}, Known: []pipeline.Fix{}, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	req.Definition = run.Definition
	if len(req.Definition) > fixRequestDefinitionMax {
		req.Definition = req.Definition[:fixRequestDefinitionMax]
	}
	req.Pipeline = rt.fixRequestPipelineName(ctx, run)
	jobs, err := rt.pipelineStore.ListPipelineJobs(ctx, run.ID)
	if err != nil {
		return req, err
	}
	for _, j := range jobs {
		if j.Status != store.PipelineStatusFailed {
			continue
		}
		if req.Job == "" {
			req.Job, req.Reason = j.Key, j.Reason
			for _, s := range j.Steps {
				if s.Status == store.PipelineStatusFailed {
					req.Step, req.ExitCode = s.Name, s.ExitCode
					if s.Reason != "" {
						req.Reason = s.Reason
					}
					break
				}
			}
		}
		text, err := rt.failedJobOutput(ctx, run.ID, j.Key)
		if err != nil {
			return req, err
		}
		if j.Key == req.Job {
			if strings.TrimSpace(text) != "" {
				lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
				req.LogTail = lines[max(0, len(lines)-fixRequestLogTail):]
			}
		}
		req.Known = append(req.Known, pipeline.SuggestFixes(baseJobKey(j.Key), text+"\n"+j.Reason)...)
	}
	return req, nil
}

// fixRequestPipelineName prefers the stored pipeline's name; the definition's own name is the fallback.
func (rt *Router) fixRequestPipelineName(ctx context.Context, run store.PipelineRun) string {
	if rt.pipelineExtras != nil && run.PipelineID != "" {
		if p, err := rt.pipelineExtras.GetPipeline(ctx, run.PipelineID); err == nil && p.Name != "" {
			return p.Name
		}
	}
	if def, err := pipeline.Parse([]byte(run.Definition)); err == nil {
		return def.Name
	}
	return ""
}

// withPipelineName fills a blank pipeline in a stored request at read time, so old rows need no migration.
func (rt *Router) withPipelineName(ctx context.Context, run store.PipelineRun, body string) string {
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &m) != nil {
		return body
	}
	if cur, ok := m["pipeline"]; ok && string(cur) != `""` && string(cur) != "null" {
		return body
	}
	name := rt.fixRequestPipelineName(ctx, run)
	if name == "" {
		return body
	}
	m["pipeline"], _ = json.Marshal(name)
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return string(out)
}

// handleProposePipelineRunFix handles POST .../pipeline-runs/{id}/fix-request:
// it assembles and stores the fix request of a failed run for an agent to use.
func (rt *Router) handleProposePipelineRunFix(w http.ResponseWriter, r *http.Request) {
	if !rt.pipelinesReady(w) {
		return
	}
	fs, ok := rt.fixRequestStore(w)
	if !ok {
		return
	}
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	if run.Status != store.PipelineStatusFailed {
		writeError(w, http.StatusConflict, "only a failed run can have a fix proposed")
		return
	}
	req, err := rt.buildFixRequest(r.Context(), run)
	if err != nil {
		rt.internalError(w, "api: build pipeline fix request failed", err)
		return
	}
	body, err := json.Marshal(req)
	if err != nil {
		rt.internalError(w, "api: encode pipeline fix request failed", err)
		return
	}
	if err := fs.SavePipelineFixRequest(r.Context(), run.ID, string(body)); err != nil {
		rt.internalError(w, "api: save pipeline fix request failed", err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleGetPipelineRunFixRequest handles GET .../pipeline-runs/{id}/fix-request.
func (rt *Router) handleGetPipelineRunFixRequest(w http.ResponseWriter, r *http.Request) {
	if !rt.pipelinesReady(w) {
		return
	}
	fs, ok := rt.fixRequestStore(w)
	if !ok {
		return
	}
	run, ok := rt.loadOwnedPipelineRun(w, r)
	if !ok {
		return
	}
	body, err := fs.GetPipelineFixRequest(r.Context(), run.ID)
	if errors.Is(err, store.ErrPipelineFixRequestNotFound) {
		writeError(w, http.StatusNotFound, "no fix request was proposed for this run")
		return
	}
	if err != nil {
		rt.internalError(w, "api: load pipeline fix request failed", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(rt.withPipelineName(r.Context(), run, body)))
}
