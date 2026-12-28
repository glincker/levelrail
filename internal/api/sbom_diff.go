package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

type sbomDiffResource struct {
	// State is ok, not_scanned or unavailable; Note explains the last two.
	State          string `json:"state"`
	Note           string `json:"note,omitempty"`
	FromDeployment string `json:"from_deployment,omitempty"`
	ToDeployment   string `json:"to_deployment,omitempty"`
	supplychain.ReleaseDiff
}

// sbomOfAttempts returns the package list of the first attempt that stored one.
func (rt *Router) sbomOfAttempts(ctx context.Context, app string, ids []string) (string, []supplychain.Package, bool) {
	// ref: 4bf13258351e
	recs := rt.supplyChainRecords(ctx, ids)
	for _, id := range ids {
		if rec, ok := recs[id]; ok && rec.SBOMBytes > 0 {
			if pkgs, ok := rt.sbomPackages(ctx, app, id); ok {
				return id, pkgs, true
			}
		}
	}
	return "", nil, false
}

// sbomOfImage finds the package list recorded for image by any of apps.
func (rt *Router) sbomOfImage(ctx context.Context, image string, apps ...string) (string, []supplychain.Package, bool) {
	for _, app := range apps {
		if id, pkgs, ok := rt.sbomOfAttempts(ctx, app, rt.promoteImageAttemptIDs(ctx, app, image)); ok {
			return id, pkgs, true
		}
	}
	return "", nil, false
}

// handleGetSBOMDiff compares the packages of two releases.
// handleGetSBOMDiff handles GET /api/v1/apps/{name}/sbom-diff. With from and to
// it compares two deploys of the app; with against or image, what would replace
// that app's running image; with nothing, the last two releases.
func (rt *Router) handleGetSBOMDiff(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	q := r.URL.Query()
	out := sbomDiffResource{State: comparePackagesOK, ReleaseDiff: supplychain.DiffReleases(nil, nil, 0)}
	missing := func(note string) {
		out.State, out.Note = comparePackagesNotScanned, note
		writeJSON(w, http.StatusOK, out)
	}
	if rt.supplyChain == nil || rt.deployAttempts == nil {
		out.State, out.Note = comparePackagesOff, "Supply chain scanning is not enabled on this server."
		writeJSON(w, http.StatusOK, out)
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	var fromID, toID string
	var from, to []supplychain.Package
	var fromOK, toOK bool
	against, image := q.Get("against"), q.Get("image")
	switch {
	case q.Get("from") != "" || q.Get("to") != "":
		a, b := rt.attemptByID(ctx, name, q.Get("from")), rt.attemptByID(ctx, name, q.Get("to"))
		if a == nil || b == nil {
			writeError(w, http.StatusNotFound, "from and to must both be deploys of this app")
			return
		}
		fromID, from, fromOK = rt.sbomOfAttempts(ctx, name, []string{a.ID})
		toID, to, toOK = rt.sbomOfAttempts(ctx, name, []string{b.ID})
	case against != "" || image != "":
		older := *svc
		if against != "" && against != name {
			// The other app's packages are only shown to someone who may read it.
			if !rt.requireReadableApp(w, r, against) {
				return
			}
			other, err := rt.apps.GetDesiredService(ctx, against)
			if err != nil {
				writeError(w, http.StatusNotFound, "app to compare against not found")
				return
			}
			older = *other
		}
		if image == "" {
			image = svc.Image
		}
		fromID, from, fromOK = rt.sbomOfImage(ctx, older.Image, older.Name, name)
		toID, to, toOK = rt.sbomOfImage(ctx, image, name, older.Name)
	default:
		attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		if err != nil {
			rt.internalError(w, "api: sbom diff: list deploys failed", err, slog.String("name", name))
			return
		}
		var ids []string
		for _, a := range attempts {
			if a.Status == store.DeployAttemptStatusSucceeded {
				ids = append(ids, a.ID)
			}
		}
		recs := rt.supplyChainRecords(ctx, ids)
		var withSBOM []string
		for _, id := range ids {
			if recs[id].SBOMBytes > 0 {
				withSBOM = append(withSBOM, id)
			}
		}
		if len(withSBOM) < 2 {
			missing("Two releases with a package list are needed to compare.")
			return
		}
		toID, to, toOK = rt.sbomOfAttempts(ctx, name, withSBOM[:1])
		fromID, from, fromOK = rt.sbomOfAttempts(ctx, name, withSBOM[1:2])
	}
	if !fromOK || !toOK {
		missing("No package list was recorded for one of the two releases.")
		return
	}
	out.FromDeployment, out.ToDeployment = fromID, toID
	out.ReleaseDiff = supplychain.DiffReleases(from, to, envIntDefault(envCompareMaxPackages, defaultCompareMaxPackages))
	writeJSON(w, http.StatusOK, out)
}
