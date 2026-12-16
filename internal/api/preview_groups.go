package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider/reporef"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// Previews of one repository and pull request form a group, derived from the
// preview rows and each app's git source, so no table of its own.

const previewSiblingURLPrefix = "PREVIEW_URL_"

type prFilesFunc func(ctx context.Context, app string, number int) ([]string, error)

type previewGroupResource struct {
	Repo     string                       `json:"repo"`
	PRNumber int                          `json:"pr_number"`
	Previews []previewGroupMemberResource `json:"previews"`
}

type previewGroupMemberResource struct {
	AppName      string `json:"app_name"`
	PreviewAppID string `json:"preview_app_id"`
	Status       string `json:"status"`
	Domain       string `json:"domain,omitempty"`
}

type previewGroupTeardownRequest struct {
	Repo     string `json:"repo"`
	PRNumber int    `json:"pr_number"`
}

type previewGroupTeardownResource struct {
	Removed []string          `json:"removed"`
	Failed  map[string]string `json:"failed,omitempty"`
}

// previewRepoKey is "host/owner/repo", so the same path on two forges never groups.
func previewRepoKey(raw string) string {
	// ref: 039b71e760d8
	r, err := reporef.Parse(raw)
	if err != nil || r.Host == "" {
		return ""
	}
	return r.Host + "/" + r.Identity()
}

// previewWantsPR reports whether the source's path filters let this pull
// request through. Unknown changed files let it through.
func (rt *Router) previewWantsPR(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent) (bool, string) {
	if !hasPushFilter(gs) {
		return true, ""
	}
	fetch := rt.prFiles
	if fetch == nil {
		fetch = func(ctx context.Context, app string, number int) ([]string, error) {
			return rt.changedFilesFn(app, changeQuery{PR: number})(ctx)
		}
	}
	files, err := fetch(ctx, appName, ev.Number)
	if err != nil {
		rt.logger.Warn("api: preview: changed files unavailable, previewing unfiltered", slog.String("app_name", appName), slog.String("error", err.Error()))
		return true, ""
	}
	v := sourcePushVerdict(gs, files, func(kept []string) repolayout.Verdict {
		return rt.dependencyVerdict(ctx, appName, gs, ev.HeadSHA, gs.AppAuth, kept)
	})
	return v.Rebuild, v.Reason
}

// unwatchedPreviewMessage skips a pull request that touches none of the app's
// watch paths. An app that already has a preview keeps being updated.
func (rt *Router) unwatchedPreviewMessage(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent) string {
	if _, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, ev.Number); !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		return ""
	}
	ok, reason := rt.previewWantsPR(ctx, appName, gs, ev)
	if ok {
		return ""
	}
	return fmt.Sprintf("ignored: pull request #%d needs no preview of %q: %s\n", ev.Number, appName, strings.TrimPrefix(reason, "skipped: "))
}

// siblingPreviewURLs maps PREVIEW_URL_<APP> to the preview address of every
// other app on the same repository that previews this pull request. A sibling
// not deployed yet gets the host it will be assigned.
func (rt *Router) siblingPreviewURLs(ctx context.Context, appName string, gs store.GitSource, ev webhook.PullRequestEvent) map[string]string {
	key := previewRepoKey(gs.RepoURL)
	if key == "" {
		return nil
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: preview: list sibling sources failed", slog.String("app_name", appName), slog.String("error", err.Error()))
		return nil
	}
	out := map[string]string{}
	for _, s := range sources {
		if s.ServiceName == appName || previewRepoKey(s.RepoURL) != key {
			continue
		}
		if u := rt.siblingPreviewURL(ctx, s.ServiceName, ev); u != "" {
			out[previewSiblingURLKey(s.ServiceName)] = u
		}
	}
	return out
}

func (rt *Router) siblingPreviewURL(ctx context.Context, name string, ev webhook.PullRequestEvent) string {
	p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, name, ev.Number)
	if err == nil && p.Domain != "" {
		return rt.previewURLFor(ctx, p.Domain)
	}
	if !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		return ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || !gs.PreviewEnabled || rt.buildOnlyApp(ctx, name) {
		return ""
	}
	target := gs.Branch
	if target == "" {
		target = webhook.DefaultBranch
	}
	settings := rt.previewSettings(ctx, name)
	if previewBranchFilterMessage(settings, target, ev) != "" {
		return ""
	}
	if previewLabelsGateMessage(previewEffectiveLabels(settings), ev) != "" {
		return ""
	}
	if ok, _ := rt.previewWantsPR(ctx, name, *gs, ev); !ok {
		return ""
	}
	host, err := rt.previewHostFor(ctx, name, ev.Number, ev.HeadRef)
	if err != nil {
		return ""
	}
	return rt.previewURLFor(ctx, host)
}

func previewSiblingURLKey(appName string) string {
	return previewSiblingURLPrefix + strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, strings.ToUpper(appName))
}

type previewGroup struct {
	repo    string
	number  int
	members []store.PreviewEnvironment
}

func (rt *Router) previewGroups(ctx context.Context) ([]previewGroup, error) {
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, fmt.Errorf("list previews: %w", err)
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list git sources: %w", err)
	}
	repos := make(map[string]string, len(sources))
	for _, s := range sources {
		repos[s.ServiceName] = previewRepoKey(s.RepoURL)
	}
	byKey := map[string]*previewGroup{}
	for _, p := range all {
		repo := repos[p.AppName]
		if repo == "" {
			continue
		}
		k := fmt.Sprintf("%s#%d", repo, p.PRNumber)
		if byKey[k] == nil {
			byKey[k] = &previewGroup{repo: repo, number: p.PRNumber}
		}
		byKey[k].members = append(byKey[k].members, p)
	}
	out := make([]previewGroup, 0, len(byKey))
	for _, g := range byKey {
		sort.Slice(g.members, func(i, j int) bool { return g.members[i].AppName < g.members[j].AppName })
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].repo != out[j].repo {
			return out[i].repo < out[j].repo
		}
		return out[i].number < out[j].number
	})
	return out, nil
}

// handleListPreviewGroups handles GET /api/v1/preview-groups.
func (rt *Router) handleListPreviewGroups(w http.ResponseWriter, r *http.Request) {
	canRead, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: list preview groups: resolve caller visibility", err)
		return
	}
	groups, err := rt.previewGroups(r.Context())
	if err != nil {
		rt.internalError(w, "api: list preview groups", err)
		return
	}
	out := []previewGroupResource{}
	for _, g := range groups {
		res := previewGroupResource{Repo: g.repo, PRNumber: g.number}
		for _, p := range g.members {
			if !filtered || canRead(p.AppName) {
				res.Previews = append(res.Previews, previewGroupMemberResource{AppName: p.AppName, PreviewAppID: p.PreviewAppID, Status: p.Status, Domain: p.Domain})
			}
		}
		if len(res.Previews) > 0 {
			out = append(out, res)
		}
	}
	writeJSON(w, http.StatusOK, pageQuery(w, r, out))
}

// handleTeardownPreviewGroup handles POST /api/v1/preview-groups/teardown.
// A caller without deploy access to every member removes nothing.
func (rt *Router) handleTeardownPreviewGroup(w http.ResponseWriter, r *http.Request) {
	var req previewGroupTeardownRequest
	if err := decodeJSONBody(r, &req); err != nil || req.Repo == "" || req.PRNumber <= 0 {
		writeError(w, http.StatusBadRequest, "repo and pr_number are required")
		return
	}
	canDeploy, filtered, err := rt.callerAppAccess(r, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: teardown preview group: resolve caller access", err)
		return
	}
	groups, err := rt.previewGroups(r.Context())
	if err != nil {
		rt.internalError(w, "api: teardown preview group", err)
		return
	}
	want := previewRepoKey(req.Repo)
	if want == "" {
		want = strings.ToLower(req.Repo)
	}
	var members []store.PreviewEnvironment
	for _, g := range groups {
		if g.repo == want && g.number == req.PRNumber {
			members = g.members
		}
	}
	if len(members) == 0 {
		writeError(w, http.StatusNotFound, "no preview group found for this repository and pull request")
		return
	}
	for _, p := range members {
		if filtered && !canDeploy(p.AppName) {
			writeError(w, http.StatusForbidden, "this group has previews of apps you cannot deploy")
			return
		}
	}
	out := previewGroupTeardownResource{Removed: []string{}}
	for _, p := range members {
		status, message := rt.teardownPreviewRecord(r.Context(), p)
		if status == http.StatusOK {
			out.Removed = append(out.Removed, p.AppName)
			continue
		}
		if out.Failed == nil {
			out.Failed = map[string]string{}
		}
		out.Failed[p.AppName] = strings.TrimSpace(message)
	}
	status := http.StatusOK
	if len(out.Failed) > 0 {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, out)
}
