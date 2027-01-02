package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// MultiRequest is one deploy attempt for N services under one app,
// fanned out from a single app.yaml's Spec.Services map. Mirrors
// Request's own fields, minus ServiceName/Service/ImageRepo (one per
// service key instead of one for the whole request) and plus AppName
// and ImageRepoBase.
type MultiRequest struct {
	// AppName identifies the store.App every fanned-out service is
	// linked to (created if it doesn't exist yet, reused if it does: see
	// DeploySpec's own doc comment). Each service's own DesiredService
	// name is "<AppName>-<serviceKey>", the flat naming convention
	// internal/api/apps_group.go's own doc comment establishes.
	AppName string
	// Services is app.yaml's services: map, keyed by service name (e.g.
	// "web", "worker").
	Services map[string]spec.Service
	// SourceDir is the local checkout root, shared by every service's
	// build: one git checkout produces every service's image.
	SourceDir string
	CommitSHA string
	// ImageRepoBase is the image name without a tag or per-service
	// suffix, e.g. "levelrail/myapp"; each service tags as
	// "<ImageRepoBase>-<serviceKey>:<CommitSHA>".
	ImageRepoBase string
	// SingleServiceName, when set, replaces "<AppName>-<serviceKey>" as
	// the sole service's name. DeploySpec rejects it alongside more than
	// one service. Set only by "apps create --file"'s build.type: static
	// path (internal/api/apps_multi.go), so the deployed site is named
	// after the app itself rather than a redundant "<app>-<service>"
	// suffix; every other caller leaves it empty.
	SingleServiceName string
	// Preview marks a pull request preview build (see Request.Preview).
	Preview bool
	// PreviewParent is the production app of a preview (see Request.PreviewParent).
	PreviewParent string
	// CheckBaseImage vets every image the services build on, and every image a compose file
	// in the checkout runs (see Request.CheckBaseImage).
	CheckBaseImage func(ctx context.Context, image string) error
	// ProjectID is the caller's project. It owns a newly created App row
	// and gates joining a memberless one (see ensureApp). Empty means no
	// project scoping.
	ProjectID string
	// AuthorizeProject, when set, lets a caller join a memberless app
	// recorded under a project it may act for (a retry without the switcher).
	AuthorizeProject func(ctx context.Context, projectID string) error
	// PublicURL renders a compose SERVICE_URL host with the port clients use.
	PublicURL func(host string) string
	// RuntimeDomains gives the address of each web-facing compose service that names none.
	RuntimeDomains func(webKeys []string) map[string]string
	// AllowBindMounts is set only when the caller holds the root ability.
	// Webhook, preview and other unattended paths leave it false, so a spec
	// carrying a hostPath volume is refused before anything is written.
	AllowBindMounts bool
	// LiveRoot marks a root caller running this deploy now (see Request.LiveRoot).
	LiveRoot bool
	// CheckServices, when set, sees every service name about to be deployed (after Procfile
	// detection and compose expansion) before anything is written; an error aborts the spec.
	CheckServices func(ctx context.Context, names []string) error
	// ShapeService, when set, edits every service after compose expansion and before it deploys.
	ShapeService func(*spec.Service)
	// TrackService, when set, opens one service's deploy record right before its deploy.
	TrackService func(ctx context.Context, req Request) ServiceTrack
	// AfterSave, when set, runs for each service before the next one deploys (see Request.AfterSave).
	AfterSave func(ctx context.Context, name string) error
}

// ServiceTrack ties one service's deploy to the record a caller keeps for it.
type ServiceTrack struct {
	// Ctx is what the service deploys under, so a cancel stops this service only.
	Ctx       context.Context
	AttemptID string
	Commit    func() error
	Progress  func(build.ProgressEvent)
	// Finish is called exactly once, also when the deploy panics.
	Finish func(error)
}

// deployTracked runs one service's deploy, and link after it, inside its record.
func (p *Pipeline) deployTracked(ctx context.Context, req Request, track func(context.Context, Request) ServiceTrack, progress func(build.ProgressEvent), link func() error) (image string, err error) {
	if track != nil {
		t := track(ctx, req)
		ctx, req.AttemptID, req.Commit = t.Ctx, t.AttemptID, t.Commit
		outer := progress
		progress = func(ev build.ProgressEvent) {
			t.Progress(ev)
			if outer != nil {
				outer(ev)
			}
		}
		done := false
		defer func() {
			if !done {
				err = errors.New("deploy panicked")
			}
			t.Finish(err)
		}()
		image, err = p.Deploy(ctx, req, progress)
		if err == nil {
			err = link()
		}
		done = true
		return image, err
	}
	if image, err = p.Deploy(ctx, req, progress); err != nil {
		return "", err
	}
	return image, link()
}

// ServiceOutcome is one service's own fan-out result: Image is set on
// success, Err is set on failure, never both.
type ServiceOutcome struct {
	ServiceKey  string
	ServiceName string
	Image       string
	Err         error
	// Warnings are config translation findings (a Procfile deploy), one
	// line each; the same list is repeated on every outcome of the deploy.
	Warnings []string
}

// ErrNoServices is returned by DeploySpec when req.Services is empty:
// there is nothing to fan out, and proceeding would create an App row
// that owns nothing.
var ErrNoServices = errors.New("deploy: no services to deploy")

// ErrBindMountRefused marks a host bind mount from a caller without the root deploy path; ErrBindMountPath marks a path that is not allowed.
var (
	ErrBindMountRefused = errors.New("host bind mount needs a root deploy")
	ErrBindMountPath    = errors.New("host bind mount path refused")
)

// ErrServicesRefused marks a spec stopped by MultiRequest.CheckServices.
var ErrServicesRefused = errors.New("services refused")

// DeploySpec fans out req into N independent Deploy calls, one per
// service key, under one store.App (created if AppName has none yet,
// reused otherwise: p.apps.GetAppByName then SaveApp, App.ID == App.Name.
func (p *Pipeline) DeploySpec(ctx context.Context, req MultiRequest, progress func(serviceKey string, ev build.ProgressEvent)) ([]ServiceOutcome, error) {
	var warnings []string
	if len(req.Services) == 0 {
		svcs, findings, ok, err := ProcfileServices(req.SourceDir, p.webPort(ctx))
		if err != nil {
			return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
		}
		if ok {
			req.Services = svcs
			// Services read from the checkout were never saved by a root caller.
			req.AllowBindMounts = false
			warnings = FindingLines(findings)
			for _, line := range warnings {
				p.logger.Warn("deploy: Procfile translation", slog.String("app", req.AppName), slog.String("finding", line))
				if progress != nil {
					progress("procfile", build.ProgressEvent{Step: "procfile", Log: line, Stream: "stdout"})
				}
			}
		}
	}
	if len(req.Services) == 0 {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, ErrNoServices)
	}
	if p.apps == nil {
		return nil, fmt.Errorf("deploy: app %q: no app store configured for a multi-service deploy (see WithAppStore)", req.AppName)
	}

	// Only mounts the caller literally submitted may use the approval; compose files come from the repo.
	if err := checkHostBindMounts(req.Services, req.AllowBindMounts); err != nil {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
	}
	submitted := req.Services
	expandOpts := []compose.ExpandOption{compose.WithPublicURL(req.PublicURL)}
	// A preview answers on its own host, never on the app's address.
	if !req.Preview {
		expandOpts = append(expandOpts, compose.WithRuntimeDomains(req.RuntimeDomains))
	}
	services, healthWarnings, err := expandComposeServices(req.Services, req.SourceDir, expandOpts...)
	if err != nil {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
	}
	req.Services = services
	if req.Preview {
		// Compose expansion can add runtime options from the repo; a preview never runs with them.
		for key, svc := range req.Services {
			svc.Runtime = nil
			svc.Labels = withSharedEnvMarks(svc.Labels, submitted)
			req.Services[key] = svc
		}
		previewDomainsFromCompose(req.Services, submitted)
	}
	fromRepo := make(map[string]spec.Service)
	for key, svc := range services {
		if orig, ok := submitted[key]; !ok || orig.Build.Type == spec.BuildCompose {
			fromRepo[key] = svc
		}
	}
	if err := checkHostBindMounts(fromRepo, false); err != nil {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
	}
	if req.CheckBaseImage != nil {
		for key, svc := range fromRepo {
			if svc.Build.Type != spec.BuildImage {
				continue
			}
			if err := req.CheckBaseImage(ctx, svc.Build.Image); err != nil {
				return nil, fmt.Errorf("deploy: app %q: service %q: %w", req.AppName, key, err)
			}
		}
	}
	if req.ShapeService != nil {
		shaped := make(map[string]spec.Service, len(req.Services))
		for key, svc := range req.Services {
			req.ShapeService(&svc)
			shaped[key] = svc
		}
		req.Services = shaped
	}
	if req.SingleServiceName != "" && len(req.Services) != 1 {
		return nil, fmt.Errorf("deploy: app %q: single_service_name requires exactly one service, got %d", req.AppName, len(req.Services))
	}
	for _, warning := range healthWarnings {
		p.logger.Warn("deploy: compose healthcheck not translatable to a readiness probe", slog.String("app", req.AppName), slog.String("detail", warning))
	}

	if req.CheckServices != nil {
		names := make([]string, 0, len(req.Services))
		for key := range req.Services {
			if req.SingleServiceName != "" {
				names = append(names, req.SingleServiceName)
				continue
			}
			names = append(names, req.AppName+"-"+key)
		}
		sort.Strings(names)
		if err := req.CheckServices(ctx, names); err != nil {
			return nil, fmt.Errorf("deploy: app %q: %w: %w", req.AppName, ErrServicesRefused, err)
		}
	}

	appID, err := p.ensureApp(ctx, req.AppName, req.ProjectID, req.AuthorizeProject)
	if err != nil {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
	}

	projectID, err := p.appProjectID(ctx, req.AppName, req.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("deploy: app %q: %w", req.AppName, err)
	}

	keys := make([]string, 0, len(req.Services))
	for k := range req.Services {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	outcomes := make([]ServiceOutcome, 0, len(keys))
	for _, key := range keys {
		svcName := req.AppName + "-" + key
		if req.SingleServiceName != "" {
			svcName = req.SingleServiceName
		}

		var svcProgress func(build.ProgressEvent)
		if progress != nil {
			svcProgress = func(ev build.ProgressEvent) { progress(key, ev) }
		}

		// A static site has no service row to link: it is a StaticSite.
		link := func() error { return nil }
		if req.Services[key].Build.Type != spec.BuildStatic {
			link = func() error {
				if err := p.apps.UpdateServiceApp(ctx, svcName, appID); err != nil {
					return fmt.Errorf("link service to app: %w", err)
				}
				return nil
			}
		}
		image, deployErr := p.deployTracked(ctx, Request{
			ServiceName: svcName,
			AppID:       appID,
			Service:     req.Services[key],
			SourceDir:   req.SourceDir,
			CommitSHA:   req.CommitSHA,
			ImageRepo:   req.ImageRepoBase + "-" + key,
			Preview:     req.Preview,

			PreviewParent:  req.PreviewParent,
			CheckBaseImage: req.CheckBaseImage,
			ProjectID:      projectID,
			LiveRoot:       req.LiveRoot,
			specApproved:   req.AllowBindMounts,
			AfterSave:      req.AfterSave,
		}, req.TrackService, svcProgress, link)
		if deployErr != nil {
			outcomes = append(outcomes, ServiceOutcome{ServiceKey: key, ServiceName: svcName, Err: deployErr})
			continue
		}

		// image here is deployStatic's own destination directory, a server
		// filesystem path that must never reach a caller (API response or
		// CLI table): report the commit it was built from instead.
		if req.Services[key].Build.Type == spec.BuildStatic {
			outcomes = append(outcomes, ServiceOutcome{ServiceKey: key, ServiceName: svcName, Image: staticOutcomeImage(req.CommitSHA)})
			continue
		}
		outcomes = append(outcomes, ServiceOutcome{ServiceKey: key, ServiceName: svcName, Image: image})
	}
	for i := range outcomes {
		outcomes[i].Warnings = warnings
	}
	return outcomes, nil
}

// SetProcfilePort wires the live Procfile web port source, read on every
// deploy so a changed runtime setting applies to the next one.
func (p *Pipeline) SetProcfilePort(f func(context.Context) int) { p.procfilePort = f }

func (p *Pipeline) webPort(ctx context.Context) int {
	if p.procfilePort == nil {
		return 0
	}
	return p.procfilePort(ctx)
}

// staticOutcomeImage is a static site's ServiceOutcome.Image: the commit
// it was built from, or "static" when no commit is known, never
// deployStatic's own destination directory.
func staticOutcomeImage(commitSHA string) string {
	if commitSHA != "" {
		return commitSHA
	}
	return "static"
}

// expandComposeServices replaces every build.type: compose entry in
// services with the real services its referenced compose file declares
// (compose.ExpandBuildService), so DeploySpec's own fan-out loop below
// never needs to know compose exists: every entry it sees by the time
// it runs is an ordinary dockerfile/image/railpack/static service. A
// service with any other build.type passes through unchanged.
//
// Returns an error, rather than silently dropping or overwriting, on a
// key collision between an expanded compose service and any other
// entry (compose-expanded or not): silently picking one would deploy
// the wrong thing under a name the operator didn't expect.
func expandComposeServices(services map[string]spec.Service, sourceDir string, opts ...compose.ExpandOption) (out map[string]spec.Service, warnings []string, err error) {
	hasCompose := false
	for _, svc := range services {
		if svc.Build.Type == spec.BuildCompose {
			hasCompose = true
			break
		}
	}
	if !hasCompose {
		return services, nil, nil
	}

	out = make(map[string]spec.Service, len(services))
	for key, svc := range services {
		if svc.Build.Type != spec.BuildCompose {
			if _, exists := out[key]; exists {
				return nil, nil, fmt.Errorf("service %q collides with a service another compose file already declared", key)
			}
			out[key] = svc
			continue
		}

		expanded, expandedWarnings, err := compose.ExpandBuildService(svc, sourceDir, opts...)
		if err != nil {
			return nil, nil, fmt.Errorf("service %q: %w", key, err)
		}
		warnings = append(warnings, expandedWarnings...)
		for expandedKey, expandedSvc := range expanded {
			if _, exists := out[expandedKey]; exists {
				return nil, nil, fmt.Errorf("service %q: compose service %q collides with another service of the same name", key, expandedKey)
			}
			out[expandedKey] = expandedSvc
		}
	}
	return out, warnings, nil
}

// previewDomainsFromCompose keeps a preview from claiming any host a compose file names: every service
// expanded from a compose file loses its domains, and the one host the caller gave the compose service
// goes to the first expanded service (sorted) that asked for a domain.
func previewDomainsFromCompose(services, submitted map[string]spec.Service) {
	var host string
	submittedKeys := make([]string, 0, len(submitted))
	for key := range submitted {
		submittedKeys = append(submittedKeys, key)
	}
	// Map order must not pick the host: the first sorted compose service that asked for one wins.
	sort.Strings(submittedKeys)
	for _, key := range submittedKeys {
		if svc := submitted[key]; svc.Build.Type == spec.BuildCompose && len(svc.Domains) > 0 {
			host = svc.Domains[0]
			break
		}
	}
	keys := make([]string, 0, len(services))
	for key := range services {
		if orig, ok := submitted[key]; !ok || orig.Build.Type == spec.BuildCompose {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	assigned := false
	for _, key := range keys {
		svc := services[key]
		wantsDomain := len(svc.Domains) > 0
		svc.Domains = nil
		if host != "" && !assigned && wantsDomain {
			svc.Domains = []string{host}
			assigned = true
		}
		services[key] = svc
	}
}

// ensureApp returns name's store.App ID, creating the row (ID == Name)
// if it doesn't exist yet. name is a service or app name, never a
// user-facing display label, so it's safe to use directly as the ID:
// the same convention migrations/0039_apps.sql's own backfill already
// establishes for every pre-existing single-service app.
func (p *Pipeline) ensureApp(ctx context.Context, name, projectID string, authorize func(context.Context, string) error) (string, error) {
	existing, err := p.apps.GetAppByName(ctx, name)
	if errors.Is(err, store.ErrAppNotFound) {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		app := store.App{ID: name, Name: name, ProjectID: projectID, CreatedAt: now, UpdatedAt: now}
		// Insert-or-nothing, then re-read: a concurrent creator may have won.
		if c, ok := p.apps.(appCreator); ok {
			if err := c.CreateAppIfAbsent(ctx, app); err != nil {
				return "", fmt.Errorf("save app: %w", err)
			}
			existing, err = p.apps.GetAppByName(ctx, name)
			if err != nil {
				return "", fmt.Errorf("look up app: %w", err)
			}
		} else {
			if err := p.apps.SaveApp(ctx, app); err != nil {
				return "", fmt.Errorf("save app: %w", err)
			}
			return app.ID, nil
		}
	} else if err != nil {
		return "", fmt.Errorf("look up app: %w", err)
	}
	return p.joinApp(ctx, existing, projectID, authorize)
}

// joinApp lets a caller into an App row. A memberless row is invisible to
// route authz, so only its recording project (or one the caller may act
// for) joins it; a row with no project is claimed by the caller.
func (p *Pipeline) joinApp(ctx context.Context, existing store.App, projectID string, authorize func(context.Context, string) error) (string, error) {
	if existing.ProjectID == projectID {
		return existing.ID, nil
	}
	lister, ok := p.apps.(appMemberLister)
	if !ok {
		return existing.ID, nil
	}
	members, err := lister.ListServicesByApp(ctx, existing.ID)
	if err != nil {
		return "", fmt.Errorf("list app members: %w", err)
	}
	if len(members) > 0 {
		return existing.ID, nil
	}
	if existing.ProjectID == "" {
		if c, ok := p.apps.(appCreator); ok {
			if err := c.ClaimApp(ctx, existing.ID, projectID); err != nil {
				return "", fmt.Errorf("claim app: %w", err)
			}
			again, err := p.apps.GetAppByName(ctx, existing.Name)
			if err != nil {
				return "", fmt.Errorf("look up app: %w", err)
			}
			existing = again
		} else {
			existing.ProjectID = projectID
			if err := p.apps.SaveApp(ctx, existing); err != nil {
				return "", fmt.Errorf("claim app: %w", err)
			}
		}
		if existing.ProjectID == projectID {
			return existing.ID, nil
		}
	}
	if authorize != nil && authorize(ctx, existing.ProjectID) == nil {
		return existing.ID, nil
	}
	return "", fmt.Errorf("app name %q: %w", existing.Name, ErrAppNameTaken)
}

// ErrAppNameTaken means the name belongs to a memberless app of another project.
var ErrAppNameTaken = errors.New("app name is already taken by another project")

// appCreator is the race-free create and claim surface; *store.DB has it.
type appCreator interface {
	CreateAppIfAbsent(ctx context.Context, a store.App) error
	ClaimApp(ctx context.Context, id, projectID string) error
}

// appMemberLister is optionally satisfied by the app store (*store.DB
// does); without it ensureApp keeps the plain join behavior.
type appMemberLister interface {
	ListServicesByApp(ctx context.Context, appID string) ([]store.DesiredService, error)
}

// checkHostBindMounts runs after compose expansion so translated volumes are
// covered too; it refuses the whole spec before any app or service write.
func checkHostBindMounts(services map[string]spec.Service, allow bool) error {
	for key, svc := range services {
		for _, v := range svc.Volumes {
			if v.HostPath == "" {
				continue
			}
			if !allow {
				return fmt.Errorf("service %q declares a host bind mount, which needs a root deploy through the API (POST /api/v1/apps/{name}/deploy-spec): %w", key, ErrBindMountRefused)
			}
			if err := bindmount.ValidateHostPath(v.HostPath); err != nil {
				return fmt.Errorf("service %q: %w: %w", key, ErrBindMountPath, err)
			}
		}
	}
	return nil
}

// withSharedEnvMarks carries the shared env limits of the submitted services onto one that
// compose expansion added, which would otherwise inherit everything.
func withSharedEnvMarks(labels map[string]string, submitted map[string]spec.Service) map[string]string {
	out := labels
	for _, mark := range []string{spec.NoSharedEnvLabel, spec.NoSharedDatabaseEnvLabel} {
		for _, svc := range submitted {
			if svc.Labels[mark] == "" || out[mark] != "" {
				continue
			}
			out = maps.Clone(out)
			if out == nil {
				out = map[string]string{}
			}
			out[mark] = svc.Labels[mark]
		}
	}
	return out
}
