package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	deployFindLive     = "live"
	deployFindReplaced = "replaced"
	deployFindNotHere  = "not_deployed"
	deployFindMaxRef   = 200
	deployFindMaxRows  = 200
)

type deployFindPromotion struct {
	Environment   string `json:"environment"`
	EnvironmentID string `json:"environment_id"`
	App           string `json:"app"`
}

type deployFindEntry struct {
	App           string `json:"app"`
	ProjectID     string `json:"project_id"`
	Environment   string `json:"environment"`
	EnvironmentID string `json:"environment_id"`
	// State is live, replaced, not_deployed, or the status of the newest matching attempt.
	State string              `json:"state"`
	Match *deploymentResource `json:"match"`
	Live  *deploymentResource `json:"live"`
	// PromoteTo lists sibling environments where a live match is missing.
	PromoteTo []deployFindPromotion `json:"promote_to"`
}

type deployFindResponse struct {
	Ref     string            `json:"ref"`
	Summary string            `json:"summary"`
	Entries []deployFindEntry `json:"entries"`
}

// handleFindDeploys finds where a commit, pull request or branch is live.
// handleFindDeploys handles GET /api/v1/deployments/find?ref=&app=: where is this
// commit, pull request or branch live, across the apps the caller can read.
func (rt *Router) handleFindDeploys(w http.ResponseWriter, r *http.Request) {
	// ref: 3406d53a5523
	ds, ok := rt.deployAttempts.(deploymentStore)
	if !ok {
		rt.internalError(w, "api: find deploys", errNoDeploymentStore)
		return
	}
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	if ref == "" || len(ref) > deployFindMaxRef {
		writeError(w, http.StatusBadRequest, "ref is required: a commit SHA, #PR number, branch or message text")
		return
	}
	visible, err := rt.visibleAppNames(r)
	if err != nil {
		rt.internalError(w, "api: find deploys: visibility", err)
		return
	}
	out, err := rt.findDeploys(r.Context(), ds, ref, r.URL.Query().Get("app"), visible)
	if err != nil {
		rt.internalError(w, "api: find deploys failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) findDeploys(ctx context.Context, ds deploymentStore, ref, app string, visible []string) (deployFindResponse, error) {
	out := deployFindResponse{Ref: ref, Entries: []deployFindEntry{}}
	matches, _, err := ds.ListDeployments(ctx, store.DeploymentFilter{Ref: ref, App: app, VisibleApps: visible, Limit: deployFindMaxRows})
	if err != nil {
		return out, fmt.Errorf("search deployments: %w", err)
	}
	if len(matches) == 0 {
		out.Summary = "no deployment matches " + ref
		return out, nil
	}
	newest := map[string]store.Deployment{}
	matchIDs := map[string]bool{}
	var images []string
	for _, d := range matches {
		if _, seen := newest[d.Attempt.ServiceName]; !seen {
			newest[d.Attempt.ServiceName] = d
		}
		matchIDs[d.Attempt.ID] = true
		// A promotion carries the image, not the commit, so the image identifies it too.
		if key := deployFindImageKey(d.Attempt); key != "" && !slices.Contains(images, key) {
			images = append(images, key)
		}
	}

	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out, fmt.Errorf("list apps: %w", err)
	}
	liveImage := map[string]bool{}
	if len(images) > 0 {
		rows, _, err := ds.ListDeployments(ctx, store.DeploymentFilter{Images: images, Live: true, App: app, VisibleApps: visible, Limit: deployFindMaxRows})
		if err != nil {
			return out, fmt.Errorf("search live images: %w", err)
		}
		for _, d := range rows {
			liveImage[d.Attempt.ID] = true
		}
	}

	envNames := map[string]string{}
	entries, err := rt.deployFindTargets(ctx, services, newest, visible, app, envNames)
	if err != nil {
		return out, err
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	live, _, err := ds.ListDeployments(ctx, store.DeploymentFilter{Live: true, VisibleApps: names, Limit: len(names) + 1})
	if err != nil {
		return out, fmt.Errorf("list live releases: %w", err)
	}
	liveByApp := map[string]store.Deployment{}
	for _, d := range live {
		liveByApp[d.Attempt.ServiceName] = d
	}

	for name, e := range entries {
		if d, ok := newest[name]; ok {
			res := rt.toDeploymentResource(d)
			e.Match, e.State = &res, d.Status
			if d.Status == store.DeploymentReady || d.Status == store.DeploymentSuperseded {
				e.State = deployFindReplaced
			}
		}
		if d, ok := liveByApp[name]; ok {
			res := rt.toDeploymentResource(d)
			e.Live = &res
			if matchIDs[d.Attempt.ID] || liveImage[d.Attempt.ID] {
				e.State = deployFindLive
			}
		}
		if e.Match == nil && e.State == deployFindNotHere && e.Environment == "" {
			continue
		}
		out.Entries = append(out.Entries, *e)
	}
	sort.Slice(out.Entries, func(i, j int) bool { return out.Entries[i].App < out.Entries[j].App })
	attachDeployFindPromotions(out.Entries)
	out.Summary = deployFindSummary(out.Entries)
	return out, nil
}

// deployFindTargets is every matched app plus, per sibling environment of its project,
// the one app promote would pick there.
func (rt *Router) deployFindTargets(ctx context.Context, services []store.DesiredService, newest map[string]store.Deployment, visible []string, app string, envNames map[string]string) (map[string]*deployFindEntry, error) {
	byName := map[string]store.DesiredService{}
	for _, s := range services {
		byName[s.Name] = s
	}
	entries := map[string]*deployFindEntry{}
	projects := map[string]bool{}
	add := func(s store.DesiredService, project string) {
		entries[s.Name] = &deployFindEntry{App: s.Name, ProjectID: project, EnvironmentID: s.EnvironmentID,
			Environment: envNames[s.EnvironmentID], State: deployFindNotHere, PromoteTo: []deployFindPromotion{}}
	}
	for name := range newest {
		s, ok := byName[name]
		if !ok {
			s = store.DesiredService{Name: name}
		}
		project, err := rt.appProject(ctx, s)
		if err != nil {
			return nil, err
		}
		if project != "" && !projects[project] {
			projects[project] = true
			envs, err := rt.environments.ListEnvironmentsByProject(ctx, project)
			if err != nil {
				return nil, fmt.Errorf("list environments: %w", err)
			}
			for _, env := range envs {
				envNames[env.ID] = env.Name
			}
		}
		add(s, project)
	}
	for _, e := range entries {
		e.Environment = envNames[e.EnvironmentID]
	}
	if app != "" {
		return entries, nil
	}
	for project := range projects {
		envs, err := rt.environments.ListEnvironmentsByProject(ctx, project)
		if err != nil {
			return nil, fmt.Errorf("list environments: %w", err)
		}
		for _, env := range envs {
			var candidates []store.DesiredService
			for _, s := range services {
				if (s.ProjectID == project || s.ProjectID == "") && s.EnvironmentID == env.ID {
					candidates = append(candidates, s)
				}
			}
			if len(candidates) != 1 || entries[candidates[0].Name] != nil {
				continue
			}
			if visible != nil && !slices.Contains(visible, candidates[0].Name) {
				continue
			}
			add(candidates[0], project)
		}
	}
	return entries, nil
}

func deployFindImageKey(a store.DeployAttempt) string {
	if a.ImageDigest != "" {
		return a.ImageDigest
	}
	if a.CommitSHA == "" {
		return ""
	}
	return a.Image
}

// attachDeployFindPromotions offers each live entry the environments of its project that miss it.
func attachDeployFindPromotions(entries []deployFindEntry) {
	for i := range entries {
		src := &entries[i]
		if src.State != deployFindLive || src.ProjectID == "" {
			continue
		}
		for _, dst := range entries {
			if dst.ProjectID != src.ProjectID || dst.State == deployFindLive || dst.EnvironmentID == "" || dst.EnvironmentID == src.EnvironmentID {
				continue
			}
			src.PromoteTo = append(src.PromoteTo, deployFindPromotion{Environment: dst.Environment, EnvironmentID: dst.EnvironmentID, App: dst.App})
		}
	}
}

// deployFindSummary reads like "live in staging, not in production".
func deployFindSummary(entries []deployFindEntry) string {
	var live, missing []string
	for _, e := range entries {
		where := e.Environment
		if where == "" {
			where = e.App
		}
		if e.State == deployFindLive {
			live = append(live, where)
		} else {
			missing = append(missing, where)
		}
	}
	live = slices.Compact(slices.Sorted(slices.Values(live)))
	missing = slices.Compact(slices.Sorted(slices.Values(missing)))
	missing = slices.DeleteFunc(missing, func(m string) bool { return slices.Contains(live, m) })
	switch {
	case len(live) == 0:
		return "not live anywhere"
	case len(missing) == 0:
		return "live in " + strings.Join(live, ", ")
	}
	return "live in " + strings.Join(live, ", ") + ", not in " + strings.Join(missing, ", ")
}
