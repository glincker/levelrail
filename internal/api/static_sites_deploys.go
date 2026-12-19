package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/staticroutes"
	"github.com/glincker/levelrail/internal/store"
)

// staticDeployEntry is one deploy of a Pages site with its own immutable URL.
type staticDeployEntry struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Source     string `json:"source"`
	CommitSHA  string `json:"commit_sha,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	// URL is empty once the deploy's files are pruned or automatic hostnames are off.
	URL string `json:"url,omitempty"`
	// Live marks the deploy the site's own domains currently serve.
	Live bool `json:"live"`
	// Promotable is true when promote would succeed: files retained and not already live.
	Promotable bool `json:"promotable"`
}

type staticDeploysResponse struct {
	Deploys []staticDeployEntry `json:"deploys"`
}

// staticDeployPager is the optional bounded read; stores without it fall back to the full load.
type staticDeployPager interface {
	ListDeployAttemptsWindow(ctx context.Context, serviceName string, limit, offset int) ([]store.DeployAttempt, int, error)
	ListStaticRetentionCandidates(ctx context.Context, serviceName string, after *store.DeployAttemptKey, limit int) ([]store.DeployAttempt, error)
}

// retainedFromPages reads retention candidates a batch at a time until KeepDeploys are retained
// or the candidates run out, so the result equals RetainedDeploys over the full history.
func retainedFromPages(ctx context.Context, pg staticDeployPager, name, svcDir string) ([]staticroutes.RetainedDeploy, error) {
	keep := staticroutes.KeepDeploys()
	var cands []store.DeployAttempt
	var after *store.DeployAttemptKey
	for {
		batch, err := pg.ListStaticRetentionCandidates(ctx, name, after, keep)
		if err != nil {
			return nil, err
		}
		cands = append(cands, batch...)
		got := staticroutes.RetainedDeploys(cands, svcDir)
		if len(got) >= keep || len(batch) < keep {
			return got, nil
		}
		k := store.KeyOf(batch[len(batch)-1])
		after = &k
	}
}

// handleListStaticSiteDeploys handles GET /api/v1/static-sites/{name}/deploys.
func (rt *Router) handleListStaticSiteDeploys(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	getter, ok := rt.staticSites.(staticSiteGetter)
	if !ok || rt.deployAttempts == nil {
		writeError(w, http.StatusNotImplemented, "static site deploys are not available on this control plane")
		return
	}
	site, err := getter.GetStaticSite(ctx, name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, "api: list static deploys: lookup", err, slog.String("name", name))
		return
	}
	if site == nil {
		writeError(w, http.StatusNotFound, "static site not found")
		return
	}
	svcDir := filepath.Dir(filepath.Clean(site.RootDir))
	var page []store.DeployAttempt
	var retainedList []staticroutes.RetainedDeploy
	if pg, ok := rt.deployAttempts.(staticDeployPager); ok {
		limit, offset := pageWindow(r, ctxListMaxLimit(ctx))
		var total int
		if page, total, err = pg.ListDeployAttemptsWindow(ctx, name, limit, offset); err == nil {
			w.Header().Set("X-Total-Count", strconv.Itoa(total))
			if filepath.Base(svcDir) == name {
				retainedList, err = retainedFromPages(ctx, pg, name, svcDir)
			}
		}
	} else {
		var attempts []store.DeployAttempt
		if attempts, err = rt.deployAttempts.ListDeployAttempts(ctx, name); err == nil {
			if filepath.Base(svcDir) == name {
				retainedList = staticroutes.RetainedDeploys(attempts, svcDir)
			}
			page = pageQueryDefault(w, r, attempts, ctxListMaxLimit(ctx))
		}
	}
	if err != nil {
		rt.internalError(w, "api: list static deploys: attempts", err, slog.String("name", name))
		return
	}
	retained := map[string]string{}
	for _, d := range retainedList {
		retained[d.Attempt.ID] = d.Dir
	}
	fallback, _ := rt.autoHost(ctx, name)
	out := staticDeploysResponse{Deploys: []staticDeployEntry{}}
	for _, a := range page {
		e := staticDeployEntry{
			ID: a.ID, Status: a.Status, Source: a.Source, CommitSHA: a.CommitSHA,
			StartedAt: a.StartedAt.UTC().Format(time.RFC3339),
		}
		if a.FinishedAt != nil {
			e.FinishedAt = a.FinishedAt.UTC().Format(time.RFC3339)
		}
		if dir, ok := retained[a.ID]; ok {
			e.Live = filepath.Clean(site.RootDir) == dir
			e.Promotable = !e.Live
			if host := staticroutes.DeployHost(fallback, a.ID); host != "" {
				e.URL = rt.publicHTTPSURL(ctx, host)
			}
		}
		out.Deploys = append(out.Deploys, e)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePromoteStaticSiteDeploy handles POST /api/v1/static-sites/{name}/deploys/{deployId}/promote.
// It is the rollback path under another name: it points the live site at that
// deploy's retained files after re-checking their content digest.
func (rt *Router) handlePromoteStaticSiteDeploy(w http.ResponseWriter, r *http.Request) {
	target, ok := rt.lookupAppAttempt(w, r)
	if !ok {
		return
	}
	if !isStaticAttempt(*target) {
		writeError(w, http.StatusConflict, "this deploy has no published files to promote")
		return
	}
	if _, ok := rt.freezeGate(w, r, target.ServiceName, freezeOverride{}); !ok {
		return
	}
	if rt.refuseIfProtectedEnvironment(w, r, target.ServiceName, hintRuntimeChangeProtected) {
		return
	}
	mark := ingress.PassMark()
	status, msg, cdnWarning := rt.rollbackStatic(r.Context(), *target)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	serving := rt.waitStaticServing(r.Context(), mark)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "promoted", "deploy_id": target.ID, "cdn_warning": cdnWarning, "serving": serving})
}

// waitStaticServing waits, bounded by the pages.serving_wait setting, for an ingress pass that began
// after the promote to apply. It returns "live" or "pending"; pending is not a failure.
func (rt *Router) waitStaticServing(ctx context.Context, mark uint64) string {
	if rt.runtimeSettings == nil || rt.reconcileNudger == nil {
		return "pending"
	}
	wait := rt.runtimeSettings.PagesServingWait(ctx)
	if wait <= 0 {
		return "pending"
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if ingress.WaitApplied(wctx, mark) {
		return "live"
	}
	return "pending"
}
