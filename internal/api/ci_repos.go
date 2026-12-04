package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	buildOnlyWebhookMessage = "build only repository: pipelines only, nothing deployed\n"
	errCodeBuildOnly        = "build_only_repository"
)

var buildOnlyDeployMessage = store.ErrBuildOnly.Error()

// refuseBuildOnly answers 409 for a repository that has no hosted app.
func refuseBuildOnly(w http.ResponseWriter, svc store.DesiredService) bool {
	// ref: 2ea79bd6a99e
	if !svc.BuildOnly() {
		return false
	}
	writeCodedError(w, http.StatusConflict, errCodeBuildOnly, buildOnlyDeployMessage)
	return true
}

type buildOnlyStore interface {
	CreateBuildOnlyService(ctx context.Context, name string) error
	ListBuildOnlyServices(ctx context.Context) ([]store.DesiredService, error)
	ConvertBuildOnlyService(ctx context.Context, name string, port int) error
}

func (rt *Router) buildOnlyApp(ctx context.Context, name string) bool {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	return err == nil && svc.BuildOnly()
}

func (rt *Router) ciRepoStore(w http.ResponseWriter) (buildOnlyStore, bool) {
	st, ok := rt.apps.(buildOnlyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "build only repositories are not available on this control plane")
	}
	return st, ok
}

type ciRepoResource struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	RepoURL string `json:"repo_url,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

// handleListCIRepos handles GET /api/v1/ci/repos.
func (rt *Router) handleListCIRepos(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.ciRepoStore(w)
	if !ok {
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: list ci repos: resolve caller failed", err)
		return
	}
	repos, err := st.ListBuildOnlyServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: list ci repos failed", err)
		return
	}
	out := []ciRepoResource{}
	for _, s := range repos {
		if !canRead(s.Name) {
			continue
		}
		res := ciRepoResource{Name: s.Name, Kind: s.Kind}
		if rt.gitSources != nil {
			gs, err := rt.gitSources.GetGitSource(r.Context(), s.Name)
			if err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
				rt.internalError(w, "api: list ci repos: load git source failed", err, slog.String("name", s.Name))
				return
			}
			if gs != nil {
				res.RepoURL, res.Branch = repoIdentity(gs.RepoURL), gs.Branch
			}
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

type createCIRepoRequest struct {
	Name string `json:"name"`
}

// handleCreateCIRepo handles POST /api/v1/ci/repos. The repository itself is
// connected afterwards through the app's git source, so every provider and
// credential type works unchanged.
func (rt *Router) handleCreateCIRepo(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.ciRepoStore(w)
	if !ok {
		return
	}
	var req createCIRepoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, pipelineBodyLimit)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if err := spec.ValidateServiceName(name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := st.CreateBuildOnlyService(r.Context(), name); errors.Is(err, store.ErrServiceExists) {
		writeError(w, http.StatusConflict, "an app with this name already exists")
		return
	} else if err != nil {
		rt.logger.Warn("api: create ci repo failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusConflict, "this name cannot be used")
		return
	}
	writeJSON(w, http.StatusCreated, ciRepoResource{Name: name, Kind: store.KindBuildOnly})
}

// handleDeleteCIRepo handles DELETE /api/v1/ci/repos/{name}. It refuses hosted
// apps, then removes the entry the same way an app is removed.
func (rt *Router) handleDeleteCIRepo(w http.ResponseWriter, r *http.Request) {
	if !rt.buildOnlyApp(r.Context(), r.PathValue("name")) {
		writeError(w, http.StatusNotFound, "build only repository not found")
		return
	}
	rt.handleDeleteApp(w, r)
}

type convertCIRepoRequest struct {
	Port int `json:"port"`
}

// handleConvertCIRepo handles POST /api/v1/ci/repos/{name}/convert.
func (rt *Router) handleConvertCIRepo(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.ciRepoStore(w)
	if !ok {
		return
	}
	var req convertCIRepoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, pipelineBodyLimit)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	name := r.PathValue("name")
	if err := st.ConvertBuildOnlyService(r.Context(), name, req.Port); errors.Is(err, store.ErrNotBuildOnly) {
		writeError(w, http.StatusNotFound, "build only repository not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: convert ci repo failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, ciRepoResource{Name: name, Kind: store.KindService})
}
