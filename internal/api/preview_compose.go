package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	nanoCPUsPerPreviewCore = 1e9
	nanoCPUsPerMilli       = 1_000_000
)

type secretNamespaceDeleter interface {
	DeleteAll(ctx context.Context, serviceName string) error
}

// deletePreviewSecrets removes every generated value and secret file stored under name.
func (rt *Router) deletePreviewSecrets(ctx context.Context, name string) error {
	if secrets.AppNamespace(name) != nil {
		return nil
	}
	for _, s := range []any{rt.composeSecrets, rt.secrets} {
		if d, ok := s.(secretNamespaceDeleter); ok {
			return d.DeleteAll(ctx, name)
		}
	}
	return nil
}

// undoPreviewSecrets reverts the values a refused deploy wrote itself, for names that got no
// service row and so would never be torn down. The caller still holds the name locks.
func (rt *Router) undoPreviewSecrets(ctx context.Context, previewName string, pending *pendingComposeSecrets) {
	members, err := rt.appGroups.ListServicesByApp(ctx, previewName)
	if err != nil {
		rt.logger.Warn("api: compose preview: keep secrets, list services failed", slog.String("error", err.Error()), slog.String("app_name", previewName))
		return
	}
	var undo []writtenComposeSecret
	for _, w := range pending.written {
		ns := w.item.namespace
		if ns == previewName && len(members) > 0 {
			continue
		}
		if _, err := rt.apps.GetDesiredService(ctx, ns); errors.Is(err, store.ErrServiceNotFound) {
			undo = append(undo, w)
		}
	}
	pending.rollback(ctx, undo)
}

// composePreview reshapes a pull request's compose file into an isolated copy of the stack.
type composePreview struct {
	name string
	// public is the one compose service key that gets domain.
	public string
	domain string
	env    map[string]string
	memory int64
	cpu    float64
	// project is the production stack's, for policy, signature, quota and registry scope.
	project string
	// stillCurrent refuses a build or deploy whose pull request closed or moved on.
	stillCurrent func(ctx context.Context) error
	// noRegistryMatch keeps stored registry credentials away from the preview's image pulls.
	noRegistryMatch bool
	// fork marks every service as deployed with a fork's limits.
	fork bool
	// imagesOnly refuses a build: every built service must have been given an image.
	imagesOnly bool
	// mail points every service's mail variables at the preview's catcher; nil is off.
	mail *previewMailCatch
	// leftover lists what the cleanup of a failed first deploy could not remove.
	leftover []string
	// caps bound the whole preview, not one service.
	maxServices int
	maxMemory   int64
	maxNanoCPUs int64
}

func (p *composePreview) checkCurrent(ctx context.Context) error {
	if p.stillCurrent == nil {
		return nil
	}
	return p.stillCurrent(ctx)
}

// prepareFile runs before magic vars resolve, so FQDN references see only the preview host.
func (p *composePreview) prepareFile(f *compose.File) {
	// ref: ce6fb3f900f8
	f.Domains = map[string]string{}
	if _, ok := f.Services[p.public]; ok && p.domain != "" {
		f.Domains[p.public] = p.domain
	}
	// A preview runs where its volumes can be removed again: never on a node the file names.
	for k, svc := range f.Services {
		svc.Node = ""
		f.Services[k] = svc
	}
	// The parent app holds the file's subnets, so a preview could never create them.
	f.DropFixedNetworks()
}

// shape strips host exposure and extra privileges, and applies the preview resource ceiling.
func (p *composePreview) shape(services []store.DesiredService) error {
	if p.maxServices > 0 && len(services) > p.maxServices {
		return fmt.Errorf("a preview may start at most %d services, this file has %d (setting %s)", p.maxServices, len(services), runtimesettings.KeyPreviewComposeMaxServices)
	}
	var totalMemory, totalNano int64
	for i := range services {
		d := &services[i]
		if len(d.BindMounts) > 0 {
			return fmt.Errorf("service %q mounts a host directory, which a preview may not do", strings.TrimPrefix(d.Name, p.name+"-"))
		}
		d.PublishedPorts, d.GrantedCaps = nil, nil
		if d.Name != p.name+"-"+p.public || p.domain == "" {
			d.Domains = nil
		}
		if d.Runtime != nil {
			opts := *d.Runtime
			opts.CapAdd, opts.NoNewPrivileges, opts.Sysctls, opts.ExtraHosts, opts.DNS = nil, nil, nil, nil, nil
			d.Runtime = &opts
		}
		d.Replicas = min(d.Replicas, 1)
		res := store.ServiceResources{}
		if d.Resources != nil {
			res = *d.Resources
		}
		if res.MemoryBytes <= 0 || (p.memory > 0 && res.MemoryBytes > p.memory) {
			res.MemoryBytes, res.SwapMemoryBytes = p.memory, 0
		}
		if nano := int64(p.cpu * nanoCPUsPerPreviewCore); res.NanoCPUs <= 0 || res.NanoCPUs > nano {
			res.NanoCPUs = nano
		}
		res.RequestMemoryBytes, res.RequestNanoCPUs, res.GPU = 0, 0, nil
		d.Resources = &res
		totalMemory += res.MemoryBytes
		totalNano += res.NanoCPUs
		d.ProjectID = p.project
		labels := maps.Clone(d.Labels)
		if labels == nil {
			labels = map[string]string{}
		}
		labels[spec.NoSharedEnvLabel] = "true"
		if p.noRegistryMatch {
			labels[spec.NoRegistryMatchLabel] = "true"
		}
		if p.fork {
			labels[forkSecuredLabel] = "true"
		}
		d.Labels = labels
		env := make(map[string]string, len(d.Env)+len(p.env))
		for k, v := range d.Env {
			env[k] = v
		}
		for k, v := range p.env {
			if _, taken := env[k]; !taken || k != "PR_NUMBER" {
				env[k] = v
			}
		}
		d.Env = env
		if p.mail != nil {
			catchPreviewMailService(d, p.mail.shared)
		}
	}
	if p.maxMemory > 0 && totalMemory > p.maxMemory {
		return fmt.Errorf("the preview asks for %d MiB of memory, over the %d MiB limit (setting %s)", totalMemory/bytesPerMiB, p.maxMemory/bytesPerMiB, runtimesettings.KeyPreviewComposeMaxMemoryMiB)
	}
	if p.maxNanoCPUs > 0 && totalNano > p.maxNanoCPUs {
		return fmt.Errorf("the preview asks for %.2f CPUs, over the %.2f limit (setting %s)", float64(totalNano)/nanoCPUsPerPreviewCore, float64(p.maxNanoCPUs)/nanoCPUsPerPreviewCore, runtimesettings.KeyPreviewComposeMaxCPUMillis)
	}
	return nil
}

// isolatePreviewVolumes refuses a volume another app mounts, and records the rest for
// teardown so a volume of a service a later push removes is not left behind.
func (rt *Router) isolatePreviewVolumes(ctx context.Context, previewName string, services []store.DesiredService) error {
	var names []string
	for _, s := range services {
		for _, v := range s.Volumes {
			names = append(names, v.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("list services: %w", err)
	}
	for _, s := range all {
		if s.AppID == previewName {
			continue
		}
		for _, v := range s.Volumes {
			if slices.Contains(names, v.Name) {
				return fmt.Errorf("volume %q already belongs to app %q", v.Name, s.Name)
			}
		}
	}
	return rt.previewEnvironments.AddPreviewPendingVolumes(ctx, previewName, names)
}

// composeParentProject is the one project every production service belongs to, "" for none.
func (rt *Router) composeParentProject(members []store.DesiredService) (string, error) {
	for _, m := range members[1:] {
		if m.ProjectID != members[0].ProjectID {
			return "", errors.New("the app's services are in different projects, move them into one to use previews")
		}
	}
	return members[0].ProjectID, nil
}

// composePublicKey is the service that serves the preview: the first one with a domain in
// production, else the first one the file itself gives a domain.
func composePublicKey(appName string, members []store.DesiredService, body []byte) (string, error) {
	var keys []string
	for _, m := range members {
		if len(m.Domains) > 0 {
			keys = append(keys, strings.TrimPrefix(m.Name, appName+"-"))
		}
	}
	if len(keys) == 0 {
		f, err := compose.Parse(body)
		if err != nil {
			return "", err
		}
		for k := range f.Domains {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "", nil
	}
	return slices.Min(keys), nil
}

// deployPreviewCompose applies the pull request's compose file under previewName, so service,
// network, volume and generated secret names are its own. No production env is passed in.
// It returns the preview's host and the name of its public service, "" when it has none.
func (rt *Router) deployPreviewCompose(ctx context.Context, appName, previewName string, gs store.GitSource, sourceDir, wantDomain string, vars previewEnvVars) (usedDomain, publicService string, err error) {
	body, err := rt.readRepoComposeFile(ctx, sourceDir, gs.ComposePath)
	if err != nil {
		return "", "", err
	}
	if err := checkRepoComposeRefs(body); err != nil {
		return "", "", err
	}
	if len(vars.Images) > 0 {
		if body, err = compose.WithImages(body, vars.Images); err != nil {
			return "", "", previewRefusal(err.Error())
		}
	}
	members, err := rt.composeMembers(ctx, appName)
	if err != nil {
		return "", "", fmt.Errorf("load the services of %q: %w", appName, err)
	}
	protectFrom := make(map[string]string, len(members))
	for _, m := range members {
		protectFrom[previewName+strings.TrimPrefix(m.Name, appName)] = m.Name
	}
	// New copies are protected by the deploy as they are saved, earlier ones here.
	copies, err := rt.composeMembers(ctx, previewName)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return "", "", fmt.Errorf("load earlier copies of %q: %w", previewName, err)
	}
	for _, m := range copies {
		if source := protectFrom[m.Name]; source != "" {
			if err := rt.protectPreviewCopy(ctx, m.Name, source); err != nil {
				return "", "", err
			}
		}
	}
	project, err := rt.composeParentProject(members)
	if err != nil {
		return "", "", err
	}
	public, err := composePublicKey(appName, members, body)
	if err != nil {
		return "", "", err
	}
	domain := wantDomain
	if public == "" {
		domain = ""
	}
	memory, cpu := previewResourceLimits(vars.Policy)
	env := map[string]string{"PREVIEW_BRANCH": vars.Branch}
	if vars.PRNumber > 0 {
		env["PREVIEW_PR_NUMBER"] = strconv.Itoa(vars.PRNumber)
		env["PR_NUMBER"] = env["PREVIEW_PR_NUMBER"]
	}
	if u := rt.previewURLFor(ctx, domain); u != "" {
		env["PREVIEW_URL"] = u
	}
	// Compose services take no organization or project variables, only the preview environment's.
	mail, err := rt.previewMailFor(ctx, appName, "")
	if err != nil {
		return "", "", err
	}
	if mail != nil {
		maps.Copy(env, previewMailVars)
	}
	p := &composePreview{mail: mail, name: previewName, public: public, domain: domain, env: env, memory: previewMemoryBytes(memory), cpu: cpu,
		project:         project,
		imagesOnly:      len(vars.Images) > 0,
		stillCurrent:    vars.StillCurrent,
		noRegistryMatch: !previewInheritsEnv(vars.Fork, vars.Policy),
		fork:            vars.Fork,
		maxServices:     rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewComposeMaxServices),
		maxMemory:       int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewComposeMaxMemoryMiB)) * bytesPerMiB,
		maxNanoCPUs:     int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPreviewComposeMaxCPUMillis)) * nanoCPUsPerMilli,
	}

	fetched, err := rt.buildPreviewCompose(ctx, appName, p, gs, sourceDir, vars.HeadSHA, body)
	if err != nil {
		return "", "", err
	}

	if err := p.checkCurrent(ctx); err != nil {
		rt.dropUnusedPreviewBuilds(ctx, previewName, fetched.builtKeys(previewName))
		return "", "", err
	}

	// Same claim limits as a push deploy: there is no signed-in caller to authorize more.
	claimCtx := withSystemDeploy(store.WithPlatformHosts(store.WithDomainClaimCaller(ctx, func() bool { return false }, ""), rt.platformHostSet))
	req := httptest.NewRequestWithContext(claimCtx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(previewName)+"/compose", nil)
	rec := httptest.NewRecorder()
	resp, ok := rt.lockedComposeDeploy(rec, req, previewName, fetched.body, composeDeployOpts{
		source: store.ComposeRevisionSourceGit, actor: "preview", noCaller: true,
		interpEnv: env, preview: p, built: fetched.built, protectFrom: protectFrom,
	})
	if !ok {
		rt.dropUnusedPreviewBuilds(ctx, previewName, fetched.builtKeys(previewName))
		reason := "compose deploy refused: " + importErrorText(rec.Body.Bytes())
		if len(p.leftover) > 0 {
			reason = cleanupPendingReason(reason, p.leftover)
		}
		return "", "", errors.New(reason)
	}
	for _, s := range resp.Services {
		if s.Name == previewName+"-"+public {
			return domain, s.Name, nil
		}
	}
	return "", "", nil
}
