package api

import (
	"encoding/json"
	"net/http"

	"github.com/glincker/levelrail/internal/repolayout"
)

const maxAffectedFiles = 5000

type affectedRequest struct {
	Branch string   `json:"branch,omitempty"`
	Files  []string `json:"files"`
	// Base and Head preview a commit range instead of a file list.
	Base string `json:"base,omitempty"`
	Head string `json:"head,omitempty"`
}

type affectedPackage struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Affected bool   `json:"affected"`
}

type affectedResponse struct {
	// AppDeploys is whether a push touching Files redeploys this app under
	// its configured deploy paths.
	AppDeploys bool              `json:"app_deploys"`
	Reason     string            `json:"reason,omitempty"`
	Packages   []affectedPackage `json:"packages"`
	// Push is what a push of this change would do; Dependency is what the
	// workspace graph says even when the app has not opted in.
	Push             repolayout.Verdict `json:"push"`
	Dependency       repolayout.Verdict `json:"dependency"`
	DependencyFilter bool               `json:"dependency_filter"`
	ChangedFiles     int                `json:"changed_files"`
}

// handleGitSourceAffected handles POST /api/v1/apps/{name}/git-source/affected:
// a dry run of which workspace packages, and this app, a changed file list
// would redeploy.
func (rt *Router) handleGitSourceAffected(w http.ResponseWriter, r *http.Request) {
	var req affectedRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := r.PathValue("name")
	byRange := len(req.Files) == 0 && req.Head != ""
	if byRange {
		for _, sha := range []string{req.Base, req.Head} {
			if err := validCommitSHA(sha); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	} else if len(req.Files) == 0 || len(req.Files) > maxAffectedFiles {
		writeError(w, http.StatusBadRequest, "files must list between 1 and 5000 changed paths, or give base and head")
		return
	}
	gs, branch, res, ok := rt.detectRepoLayout(w, r, name, req.Branch)
	if !ok {
		return
	}
	if byRange {
		files, err := rt.changedFilesFn(name, changeQuery{Base: req.Base, Head: req.Head})(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, "could not list the files changed between base and head")
			return
		}
		req.Files = files
	}
	ref := req.Head
	if ref == "" {
		ref = branch
	}
	allowApp := gitHubAppTokenAllowed(r.Context())
	graph := func(files []string) repolayout.Verdict {
		return rt.dependencyVerdict(r.Context(), name, *gs, ref, allowApp, files)
	}
	hit := map[string]bool{}
	for _, d := range repolayout.Affected(req.Files, res.Packages) {
		hit[d] = true
	}
	out := affectedResponse{Packages: make([]affectedPackage, 0, len(res.Packages))}
	for _, p := range res.Packages {
		out.Packages = append(out.Packages, affectedPackage{Name: p.Name, Dir: p.Dir, Affected: hit[p.Dir]})
	}
	out.Dependency = graph(req.Files)
	out.Push = pushVerdict(deployPathFilter(*gs), gs.DependencyFilter, req.Files, graph)
	if deployPathFilter(*gs).IsZero() && !gs.DependencyFilter {
		out.Push = repolayout.Verdict{Rebuild: true, Code: codeDeployPaths, Reason: "rebuild: no push filter is configured"}
	}
	out.DependencyFilter, out.ChangedFiles = gs.DependencyFilter, len(req.Files)
	out.AppDeploys = out.Push.Rebuild
	if !out.Push.Rebuild {
		out.Reason = out.Push.Reason
	}
	writeJSON(w, http.StatusOK, out)
}
