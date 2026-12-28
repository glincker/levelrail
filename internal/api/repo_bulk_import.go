package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/repoplan"
	"github.com/glincker/levelrail/internal/spec"
)

const (
	repoBulkMax     = 20
	repoBulkTimeout = 45 * time.Second

	repoBulkWouldCreate = "would_create"
	repoBulkCreated     = "created"
	repoBulkFailed      = "failed"
)

type repoBulkEntry struct {
	RepoURL string `json:"repo_url"`
	Branch  string `json:"branch,omitempty"`
	Name    string `json:"name,omitempty"`
	Port    int    `json:"port,omitempty"`
}

type repoBulkRequest struct {
	Repos     []repoBulkEntry `json:"repos"`
	ProjectID string          `json:"project_id,omitempty"`
	// DryRun returns the plan and creates nothing.
	DryRun bool `json:"dry_run,omitempty"`
	Deploy bool `json:"deploy,omitempty"`
}

type repoBulkResult struct {
	RepoURL       string   `json:"repo_url"`
	Branch        string   `json:"branch"`
	Name          string   `json:"name,omitempty"`
	Renamed       bool     `json:"renamed,omitempty"`
	BuildType     string   `json:"build_type,omitempty"`
	BuildPath     string   `json:"build_path,omitempty"`
	BaseDirectory string   `json:"base_directory,omitempty"`
	Port          int      `json:"port,omitempty"`
	EnvKeys       []string `json:"env_keys,omitempty"`
	Status        string   `json:"status"`
	Message       string   `json:"message,omitempty"`
}

type repoBulkResponse struct {
	DryRun  bool             `json:"dry_run"`
	Results []repoBulkResult `json:"results"`
}

// freeAppName returns want, or want with a number, so it clashes with nothing in taken.
func freeAppName(want string, taken map[string]bool) string {
	// ref: 20b9553b2aa6
	if !taken[want] {
		return want
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf("-%d", i)
		base := want
		if len(base)+len(suffix) > appwizard.MaxAppNameLen {
			base = strings.TrimRight(base[:appwizard.MaxAppNameLen-len(suffix)], "-")
		}
		if name := base + suffix; !taken[name] {
			return name
		}
	}
}

func (rt *Router) planRepoBulk(r *http.Request, e repoBulkEntry, taken map[string]bool) repoBulkResult {
	res := repoBulkResult{RepoURL: strings.TrimSpace(e.RepoURL), Branch: strings.TrimSpace(e.Branch), Status: repoBulkWouldCreate}
	fail := func(msg string) repoBulkResult {
		res.Status, res.Message = repoBulkFailed, msg
		return res
	}
	if err := requireHTTPOrHTTPSScheme(res.RepoURL); err != nil {
		return fail("repo_url must be a public http or https git URL")
	}
	if res.Branch == "" {
		return fail("branch is required")
	}
	ctx, cancel := context.WithTimeout(r.Context(), repoBulkTimeout)
	defer cancel()
	a, err := rt.previewAnalyze(ctx, res.RepoURL, res.Branch, rt.analysisToken(r, res.RepoURL))
	if err != nil {
		return fail("the repository could not be read")
	}
	res.BuildType, res.BuildPath = a.Build.Type, a.Build.DockerfilePath
	res.BaseDirectory, res.Port = a.Build.BaseDirectory, a.Port.Value
	if e.Port > 0 {
		res.Port = e.Port
	}
	for _, k := range a.Env {
		res.EnvKeys = append(res.EnvKeys, k.Key)
	}
	want := strings.TrimSpace(e.Name)
	if want == "" {
		want = a.Name.Value
	}
	if want == "" {
		return fail("no app name could be derived; set one")
	}
	res.Name = freeAppName(want, taken)
	res.Renamed = res.Name != want
	taken[res.Name] = true
	if res.Port == 0 && res.BuildType != repoplan.KindStatic {
		return fail("no listening port could be detected; set one")
	}
	return res
}

// createRepoBulk makes one app through the same requests a single create sends,
// so abilities, quotas, policies and audit apply to each.
func (rt *Router) createRepoBulk(r *http.Request, req repoBulkRequest, res *repoBulkResult) {
	doer := rt.iacDoer(r)
	ctx := r.Context()
	app := appResource{Name: res.Name, Image: res.Name + spec.PendingImageTag, Port: res.Port, ProjectID: req.ProjectID}
	if err := doer.Do(ctx, http.MethodPost, "/api/v1/apps", app, nil); err != nil {
		res.Status, res.Message = repoBulkFailed, err.Error()
		return
	}
	res.Status = repoBulkCreated
	base := "/api/v1/apps/" + url.PathEscape(res.Name)
	source := setGitSourceRequest{RepoURL: res.RepoURL, Branch: res.Branch, BuildType: res.BuildType, BuildPath: res.BuildPath, BaseDirectory: res.BaseDirectory}
	if err := doer.Do(ctx, http.MethodPut, base+"/git-source", source, nil); err != nil {
		res.Status, res.Message = repoBulkFailed, "the app was created but connecting the repository failed: "+err.Error()
		return
	}
	if req.Deploy {
		build := triggerBuildRequest{RepoURL: res.RepoURL, Ref: res.Branch, Build: triggerBuildBuildInput{Type: res.BuildType, Path: res.BuildPath, BaseDirectory: res.BaseDirectory}}
		if err := doer.Do(ctx, http.MethodPost, base+"/builds", build, nil); err != nil {
			res.Message = "created, not deployed: " + err.Error()
		}
	}
}

// handleRepoBulkImport handles POST /api/v1/imports/repos/bulk.
func (rt *Router) handleRepoBulkImport(w http.ResponseWriter, r *http.Request) {
	var req repoBulkRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if len(req.Repos) == 0 || len(req.Repos) > repoBulkMax {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("send between 1 and %d repositories", repoBulkMax))
		return
	}
	taken, err := rt.existingAppNames(r.Context())
	if err != nil {
		rt.internalError(w, "api: repo bulk import: list apps failed", err)
		return
	}
	out := repoBulkResponse{DryRun: req.DryRun, Results: make([]repoBulkResult, 0, len(req.Repos))}
	for _, e := range req.Repos {
		if errors.Is(r.Context().Err(), context.Canceled) {
			return
		}
		res := rt.planRepoBulk(r, e, taken)
		if !req.DryRun && res.Status == repoBulkWouldCreate {
			rt.createRepoBulk(r, req, &res)
		}
		out.Results = append(out.Results, res)
	}
	if !req.DryRun {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, out)
}
