package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

var buildInputNameRe = lazyre.New(`^[A-Za-z_][A-Za-z0-9_]*$`)

type gitBuildInputStore interface {
	SetGitSourceBuildInputs(ctx context.Context, service string, args map[string]string, secrets []string) error
}

type gitBuildInputsRequest struct {
	Args    map[string]string `json:"args"`
	Secrets []string          `json:"secret_names"`
}

type gitBuildInputsResource struct {
	Args    map[string]string `json:"args"`
	Secrets []string          `json:"secret_names"`
}

// checkBuildInputs refuses names a build cannot take and build types that ignore them.
func checkBuildInputs(gs store.GitSource, req gitBuildInputsRequest) error {
	// ref: a34e60653fc2
	if len(req.Args) == 0 && len(req.Secrets) == 0 {
		return nil
	}
	b, err := gs.SpecBuild()
	if err != nil {
		return err
	}
	if b.Type != spec.BuildDockerfile && !b.RunsStaticBuild() {
		return fmt.Errorf("build arguments and secrets need a Dockerfile or a static build command, this source builds with %s", b.Type)
	}
	for name := range req.Args {
		if !buildInputNameRe.MatchString(name) {
			return fmt.Errorf("%q is not a valid build argument name", name)
		}
	}
	for _, name := range req.Secrets {
		if !buildInputNameRe.MatchString(name) {
			return fmt.Errorf("%q is not a valid secret name", name)
		}
	}
	return nil
}

func buildInputsOf(args map[string]string, secrets []string) gitBuildInputsResource {
	out := gitBuildInputsResource{Args: args, Secrets: secrets}
	if out.Args == nil {
		out.Args = map[string]string{}
	}
	if out.Secrets == nil {
		out.Secrets = []string{}
	}
	return out
}

func (rt *Router) loadGitSourceOr404(w http.ResponseWriter, r *http.Request) (*store.GitSource, bool) {
	gs, err := rt.gitSources.GetGitSource(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no repository is connected to this app")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: load git source for build inputs failed", err, slog.String("name", r.PathValue("name")))
		return nil, false
	}
	return gs, true
}

// handleGetGitBuildInputs returns the build args and secret names of an app's git source.
func (rt *Router) handleGetGitBuildInputs(w http.ResponseWriter, r *http.Request) {
	gs, ok := rt.loadGitSourceOr404(w, r)
	if ok {
		writeJSON(w, http.StatusOK, buildInputsOf(gs.BuildArgs, gs.BuildSecrets))
	}
}

// handleSetGitBuildInputs replaces them. Secret values are set through the secrets API, never here.
func (rt *Router) handleSetGitBuildInputs(w http.ResponseWriter, r *http.Request) {
	var req gitBuildInputsRequest
	if !decodeReq(w, r, &req) {
		return
	}
	gs, ok := rt.loadGitSourceOr404(w, r)
	if !ok {
		return
	}
	if err := checkBuildInputs(*gs, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, ok := rt.gitSources.(gitBuildInputStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "build inputs are not available on this control plane")
		return
	}
	slices.Sort(req.Secrets)
	req.Secrets = slices.Compact(req.Secrets)
	if err := st.SetGitSourceBuildInputs(r.Context(), gs.ServiceName, req.Args, req.Secrets); err != nil {
		rt.internalError(w, "api: save build inputs failed", err, slog.String("name", gs.ServiceName))
		return
	}
	rt.logger.Info("api: git source build inputs updated", slog.String("name", gs.ServiceName), slog.Int("args", len(req.Args)), slog.Int("secrets", len(req.Secrets)))
	writeJSON(w, http.StatusOK, buildInputsOf(req.Args, req.Secrets))
}
