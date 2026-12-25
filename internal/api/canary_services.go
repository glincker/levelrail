package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// gitCopyFrom is the connected source a copy of one service is built from.
type gitCopyFrom struct {
	source store.GitSource
	// key names the service in source.Services, additional is its entry in source.AdditionalServices.
	// Without either the source builds this one service.
	key        string
	additional *store.GitSourceBuild
}

// shared reports whether a push of the source deploys other services too.
func (f gitCopyFrom) shared() bool { return f.key != "" || f.additional != nil }

// specBuild is how a push builds the service from the checkout at dir.
func (f gitCopyFrom) specBuild(dir string) (spec.Build, error) {
	// ref: eabca56395da
	switch {
	case f.key != "":
		return deploy.ServiceBuild(f.source.Services, f.key, dir)
	case f.additional != nil:
		return spec.Build{Type: f.additional.BuildType, Path: f.additional.BuildPath}, nil
	}
	return f.source.SpecBuild()
}

// sharedGitSource is a connected source whose push deploys several services of one app.
type sharedGitSource struct {
	source  store.GitSource
	owner   store.DesiredService
	appName string
	members []store.DesiredService
}

const (
	whyCanaryNotDeployed  = "the connected repository does not deploy this service, use an image instead"
	whyCanaryOtherPlace   = "this service is in another project or environment than the app that holds the repository, move them together first"
	whyCanaryManySources  = "several connected repositories deploy services of this app, so the right one is not clear; use an image instead"
	whyCanaryReadyImage   = "this service runs a ready made image, use an image instead"
	whyCanaryNotAContaine = "this service is not built as a container, so it cannot run beside the live version"
)

// sharedGitSourceOf finds the source that deploys svc together with its siblings; nil when there is
// none, or when more than one could and why says so.
func (rt *Router) sharedGitSourceOf(ctx context.Context, svc store.DesiredService) (shared *sharedGitSource, why string, err error) {
	if rt.appGroups == nil || rt.gitSources == nil || rt.gitSourceSecrets == nil || rt.builder == nil {
		return nil, "", nil
	}
	// The same name a push gives the group.
	appName := cmp.Or(svc.AppID, svc.Name)
	members, err := rt.appGroups.ListServicesByApp(ctx, appName)
	if err != nil {
		return nil, "", fmt.Errorf("list services of the app: %w", err)
	}
	holders := members
	// An app that only holds the repository is not always a member of the group it deploys.
	if holder, gerr := rt.apps.GetDesiredService(ctx, appName); gerr == nil && holder.AppID == "" {
		holders = append(append([]store.DesiredService(nil), members...), *holder)
	} else if gerr != nil && !errors.Is(gerr, store.ErrServiceNotFound) {
		return nil, "", fmt.Errorf("load the app that holds the repository: %w", gerr)
	}
	connected, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list git sources: %w", err)
	}
	has := make(map[string]bool, len(connected))
	for _, c := range connected {
		has[c.ServiceName] = true
	}
	for _, h := range holders {
		if !has[h.Name] {
			continue
		}
		gs, err := rt.gitSources.GetGitSource(ctx, h.Name)
		if errors.Is(err, store.ErrGitSourceNotFound) {
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("load git source: %w", err)
		}
		if gs == nil || gs.RepoURL == "" || (len(gs.Services) == 0 && len(gs.AdditionalServices) == 0) {
			continue
		}
		if shared != nil {
			return nil, whyCanaryManySources, nil
		}
		shared = &sharedGitSource{source: *gs, owner: h, appName: appName, members: members}
	}
	return shared, "", nil
}

// pick returns how m is built from the shared source. deployed is false when a push does not touch
// m; a deployed service without a build runs a ready made image.
func (s *sharedGitSource) pick(m store.DesiredService) (from *gitCopyFrom, deployed bool, why string) {
	if m.ProjectID != s.owner.ProjectID || m.EnvironmentID != s.owner.EnvironmentID {
		return nil, false, whyCanaryOtherPlace
	}
	if len(s.source.Services) == 0 {
		buildType := s.source.BuildType
		from = &gitCopyFrom{source: s.source}
		if m.Name != s.owner.Name {
			b, ok := s.source.AdditionalServices[m.Name]
			if !ok {
				return nil, false, whyCanaryNotDeployed
			}
			buildType, from.additional = b.BuildType, &b
		}
		if buildType == spec.BuildStatic {
			return nil, false, whyCanaryNotAContaine
		}
		return from, true, ""
	}
	key, ok := strings.CutPrefix(m.Name, s.appName+"-")
	if !ok {
		return nil, false, whyCanaryNotDeployed
	}
	svc, declared := s.source.Services[key]
	if !declared || svc.Build.Type == spec.BuildCompose {
		if !s.hasCompose() {
			return nil, false, whyCanaryNotDeployed
		}
		// The compose file is only read at build time; a service it builds carries a local image.
		if m.ImageIDRef == "" {
			return nil, true, whyCanaryReadyImage
		}
	}
	switch svc.Build.Type {
	case spec.BuildImage:
		return nil, true, whyCanaryReadyImage
	case spec.BuildStatic:
		return nil, false, whyCanaryNotAContaine
	}
	return &gitCopyFrom{source: s.source, key: key}, true, ""
}

func (s *sharedGitSource) hasCompose() bool {
	for _, svc := range s.source.Services {
		if svc.Build.Type == spec.BuildCompose {
			return true
		}
	}
	return false
}

// serviceKey is the short name of m inside the repository.
func (s *sharedGitSource) serviceKey(m store.DesiredService) string {
	if len(s.source.Services) == 0 {
		return m.Name
	}
	return strings.TrimPrefix(m.Name, s.appName+"-")
}

// canaryGitSource returns what a canary of svc is built from: its own source, else its entry in the
// source that deploys it together with other services.
func (rt *Router) canaryGitSource(ctx context.Context, svc store.DesiredService) (*gitCopyFrom, string, error) {
	gs, why, err := rt.candidateGitSource(ctx, svc.Name)
	if err != nil {
		return nil, "", err
	}
	if gs != nil {
		return &gitCopyFrom{source: *gs}, "", nil
	}
	shared, ambiguous, err := rt.sharedGitSourceOf(ctx, svc)
	if err != nil {
		return nil, "", err
	}
	if shared == nil {
		return nil, cmp.Or(ambiguous, why), nil
	}
	from, _, reason := shared.pick(svc)
	return from, reason, nil
}

// callerMayBuildFrom checks that the caller may deploy the app that holds the repository, because its
// credential fetches the version. A refusal does not name that app.
func (rt *Router) callerMayBuildFrom(w http.ResponseWriter, r *http.Request, svc store.DesiredService, from gitCopyFrom) bool {
	owner := from.source.ServiceName
	if owner == svc.Name {
		return true
	}
	allowed, _, err := rt.callerAppAccess(r, AbilityDeploy)
	if err != nil {
		rt.internalError(w, "api: build a copy: check access to the repository", err, slog.String("name", svc.Name))
		return false
	}
	if !rt.canReadDeploymentApp(r.Context(), allowed, owner) {
		writeError(w, http.StatusForbidden, "this service is built from the repository of another app you cannot deploy, ask for deploy access to it or use an image instead")
		return false
	}
	return true
}

type canaryServiceResource struct {
	// Name is the app a canary of this service is started on.
	Name string `json:"name"`
	// Service is its name in the repository.
	Service string `json:"service"`
	// FromGit is false for a service that runs a ready made image.
	FromGit bool `json:"from_git"`
	Active  bool `json:"active"`
	// Reason says why this service cannot take a share of traffic now.
	Reason string `json:"reason,omitempty"`
}

// writeCanary answers with the canary of name and, for a repository that deploys several services,
// the ones the caller can pick.
func (rt *Router) writeCanary(w http.ResponseWriter, r *http.Request, status int, name string, c store.CanaryRelease, ok bool) {
	out := rt.toCanaryResource(r.Context(), name, c, ok)
	if err := rt.addCanarySource(r, name, &out); err != nil {
		// The canary itself is known, so a failed lookup only hides the choices.
		rt.logger.Warn("api: canary: read its repository failed", slog.String("name", name), slog.String("error", err.Error()))
	}
	writeJSON(w, status, out)
}

func (rt *Router) addCanarySource(r *http.Request, name string, out *canaryResource) error {
	ctx := r.Context()
	gs, _, err := rt.candidateGitSource(ctx, name)
	if err != nil {
		return err
	}
	if gs != nil && !out.Active {
		out.GitRef = productionBranch(*gs)
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		// The name of a group of services, which may have no service of its own.
		svc = &store.DesiredService{Name: name}
	} else if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	services, err := rt.visibleSharedServices(r, *svc)
	if err != nil || len(services) == 0 {
		return err
	}
	releases, err := rt.canaries.ListCanaryReleases(ctx)
	if err != nil {
		return fmt.Errorf("list canaries: %w", err)
	}
	active := make(map[string]bool, len(releases))
	for _, rel := range releases {
		active[rel.ServiceName] = true
	}
	for _, s := range services {
		if s.svc.Name == name && s.from != nil && !out.Active {
			out.GitRef = productionBranch(s.from.source)
		}
		out.Services = append(out.Services, canaryServiceResource{
			Name: s.svc.Name, Service: s.key, FromGit: s.from != nil, Active: active[s.svc.Name],
			Reason: canaryServiceReason(s.svc, s.from != nil),
		})
	}
	return nil
}

// sharedService is one service of a repository that deploys several; from is nil when it runs a ready made image.
type sharedService struct {
	svc  store.DesiredService
	key  string
	from *gitCopyFrom
}

// visibleSharedServices lists the services deployed together with svc that the caller may see. It is
// empty when svc has a repository of its own or the caller may not see the app that holds the shared one.
func (rt *Router) visibleSharedServices(r *http.Request, svc store.DesiredService) ([]sharedService, error) {
	shared, _, err := rt.sharedGitSourceOf(r.Context(), svc)
	if err != nil || shared == nil {
		return nil, err
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil || !canSee(shared.owner.Name) {
		return nil, err
	}
	var out []sharedService
	for _, m := range shared.members {
		if from, deployed, _ := shared.pick(m); deployed && canSee(m.Name) {
			out = append(out, sharedService{svc: m, key: shared.serviceKey(m), from: from})
		}
	}
	return out, nil
}

// canaryServiceReason says why m can never take a share of traffic as it is set up now, or "".
func canaryServiceReason(m store.DesiredService, fromGit bool) string {
	switch {
	case fromGit && (m.Image == "" || spec.IsPendingImage(m.Image)):
		return canaryNoLiveVersionMsg
	case len(m.Domains) == 0 && !ingress.ServesHTTP(m):
		return "this service gets no web requests, so there is no traffic to share"
	}
	return canarySetupReason(m, fromGit)
}
