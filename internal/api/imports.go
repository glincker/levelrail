package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/importplan"
	"github.com/glincker/levelrail/internal/store"
)

// importPlanBodyLimit bounds the pasted input, compose files included.
const importPlanBodyLimit = 2 * importplan.MaxInputBytes

// publicRailpackHosts are the only hosts the Railpack detection fallback
// clones from, since build.Detect does not use the SSRF-guarded client.
var publicRailpackHosts = map[string]bool{"github.com": true, "gitlab.com": true, "bitbucket.org": true, "codeberg.org": true}

// handleImportPlan handles POST /api/v1/imports/plan: it classifies the
// input and returns a deployment plan preview. Nothing is created; a deploy
// uses the existing create, build and compose endpoints from the plan.
func (rt *Router) handleImportPlan(w http.ResponseWriter, r *http.Request) {
	var in importplan.Input
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, importPlanBodyLimit)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	deps := importplan.Deps{Detect: rt.importDetect}
	if rt.importFiles != nil {
		deps.Files = rt.importFiles()
	}
	plan, err := importplan.Plan(r.Context(), in, deps)
	if err != nil {
		if errors.Is(err, importplan.ErrEmptyInput) || errors.Is(err, importplan.ErrUnclassified) || strings.HasPrefix(err.Error(), "importplan:") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		rt.internalError(w, "api: import plan failed", err)
		return
	}
	rt.resolveImportRef(r.Context(), plan)
	rt.markImportConflicts(r, plan)
	writeJSON(w, http.StatusOK, plan)
}

// resolveImportRef fills plan.Ref with the repo's main, master or first
// branch, so a build can be triggered from the plan without another lookup.
func (rt *Router) resolveImportRef(ctx context.Context, plan *importplan.DeploymentPlan) {
	if plan.Source != importplan.SourceRepo || plan.Ref != "" {
		return
	}
	plan.Ref = "main"
	u, err := url.Parse(plan.RepoURL)
	if err != nil || !publicRailpackHosts[strings.ToLower(u.Hostname())] || rt.listBranches == nil {
		return
	}
	branches, _, err := rt.listBranches(ctx, plan.RepoURL)
	if err != nil || len(branches) == 0 {
		return
	}
	plan.Ref = branches[0]
	for _, want := range []string{"main", "master"} {
		for _, b := range branches {
			if b == want {
				plan.Ref = want
				return
			}
		}
	}
}

func (rt *Router) importDetect(ctx context.Context, repoURL, ref string) (string, error) {
	u, err := url.Parse(repoURL)
	if err != nil || !publicRailpackHosts[strings.ToLower(u.Hostname())] || rt.detect == nil {
		return "", nil
	}
	res, err := rt.detect(ctx, build.DetectRequest{RepoURL: repoURL, Ref: ref, ScanDockerfile: scanDockerfile})
	if err != nil || res == nil {
		return "", nil
	}
	return res.Provider, nil
}

// markImportConflicts flags planned names that already exist, limited to the
// apps the caller may see so another team's names are not revealed.
func (rt *Router) markImportConflicts(r *http.Request, plan *importplan.DeploymentPlan) {
	fs, ok := rt.apps.(appFilterStore)
	if !ok || len(plan.Resources) == 0 {
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return
	}
	names, err := fs.ListAppNamesFiltered(r.Context(), store.AppListFilter{})
	if err != nil {
		return
	}
	existing := make(map[string]bool, len(names))
	for _, n := range names {
		if canRead(n) {
			existing[n] = true
		}
	}
	plan.MarkConflicts(existing)
}
