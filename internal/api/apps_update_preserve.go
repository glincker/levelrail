package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// decodeAppUpdate decodes a PUT body into req and reports which top-level
// keys it carried, so an omitted field keeps its stored value while an
// explicit empty value or null clears it.
func decodeAppUpdate(w http.ResponseWriter, r *http.Request, req *appResource) (map[string]bool, bool) {
	var raw json.RawMessage
	if !decodeReq(w, r, &raw) {
		return nil, false
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || json.Unmarshal(raw, req) != nil {
		writeError(w, http.StatusBadRequest, msgInvalidRequestBody)
		return nil, false
	}
	sent := make(map[string]bool, len(keys))
	for k := range keys {
		// encoding/json folds names with Unicode simple folding (EqualFold), so a
		// lowercase pass would miss keys such as a long s and drop a sent field.
		for _, name := range appUpdateFields {
			if strings.EqualFold(k, name) {
				sent[name] = true
			}
		}
	}
	return sent, true
}

// appUpdateFields lists the keys mergeOmittedAppFields can fill from storage.
var appUpdateFields = []string{
	"image", "port", "host_port", "published_ports", "bind_address", "domains", "env",
	"resources", "health", "hooks", "strategy", "replicas", "icon", "next_cache", "next_image_cache", "labels", "command", "entrypoint", "user", "working_dir", "tolerations", "affinity", "dns_names",
	"registry_credential",
}

// mergeOmittedAppFields fills every settable field the body left out with
// the stored value, the one place PUT's omitted-versus-empty rule lives.
func mergeOmittedAppFields(req *appResource, existing store.DesiredService, sent map[string]bool) {
	keep := func(key string, apply func()) {
		if !sent[key] {
			apply()
		}
	}
	keep("image", func() { req.Image = existing.Image })
	keep("port", func() { req.Port = existing.Port })
	keep("host_port", func() { req.HostPort = existing.HostPort })
	keep("published_ports", func() { req.PublishedPorts = existing.PublishedPorts })
	keep("bind_address", func() { req.BindAddress = existing.BindAddress })
	keep("domains", func() { req.Domains = existing.Domains })
	keep("env", func() { req.Env = existing.Env })
	keep("resources", func() { req.Resources = existing.Resources })
	keep("health", func() { req.Health = existing.Health })
	keep("hooks", func() { req.Hooks = existing.Hooks })
	keep("strategy", func() { req.Strategy = existing.Strategy })
	keep("replicas", func() { req.Replicas = existing.Replicas })
	keep("icon", func() { req.Icon = existing.Icon })
	keep("next_cache", func() { req.NextCache = existing.NextCache })
	keep("next_image_cache", func() { req.NextImageCache = existing.NextImageCache })
	keep("labels", func() { req.Labels = existing.Labels })
	keep("command", func() { req.Command = existing.Command })
	keep("entrypoint", func() { req.Entrypoint = existing.Entrypoint })
	keep("user", func() { req.User = existing.User })
	keep("working_dir", func() { req.WorkingDir = existing.WorkingDir })
	keep("tolerations", func() { req.Tolerations, _ = placement.DecodeRules(existing.Tolerations, nil) })
	keep("dns_names", func() { req.DNSNames = existing.InternalDNSNames })
	keep("affinity", func() { _, req.Affinity = placement.DecodeRules(nil, existing.Affinity) })
}

// Host directories are root's to hand out, so only root may choose what runs beside them.
func (rt *Router) refuseBindMountRun(w http.ResponseWriter, r *http.Request, mounts []store.ServiceBindMount, chosen bool) bool {
	if !chosen || len(mounts) == 0 || rt.callerHasAbility(r, AbilityRoot) {
		return false
	}
	writeError(w, http.StatusForbidden, msgBindMountRun)
	return true
}

const msgBindMountRun = "this app mounts host directories: changing what it runs needs the root ability"

// refuseBindMountApps is refuseBindMountRun for callers that hold only app names; an unreadable app refuses.
func (rt *Router) refuseBindMountApps(w http.ResponseWriter, r *http.Request, names ...string) bool {
	mounts, err := rt.bindMountsOf(r.Context(), names...)
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return true
	}
	return rt.refuseBindMountRun(w, r, mounts, true)
}

// envTier is one shared env scope: a sharedKind constant and its id.
type envTier struct{ kind, id string }

// lockRunKeys orders shared env writes with host mounts joining a tier: each side checks the other and
// writes under it. Take it after app name locks, never before one.
func lockRunKeys() func() { return lockAppName("shared-run-keys/") }

// holdRunKeys takes lockRunKeys when the gate can apply: a caller without root writing a code-running key.
func (rt *Router) holdRunKeys(r *http.Request, keys []string) (release func()) {
	if !slices.ContainsFunc(keys, envrules.RunsCode) || rt.callerHasAbility(r, AbilityRoot) {
		return func() {}
	}
	return lockRunKeys()
}

// holdBindMountJoin checks that the caller may bring name's host mounts into a project or environment. The
// lock is kept until release, so call it after the join is written.
func (rt *Router) holdBindMountJoin(r *http.Request, name, projectID, environmentID string) (release func(), refused bool, err error) {
	if rt.callerHasAbility(r, AbilityRoot) {
		return func() {}, false, nil
	}
	release = lockRunKeys()
	mounts, err := rt.bindMountsOf(r.Context(), name)
	if err == nil {
		refused, err = rt.bindMountJoinRefused(r, mounts, projectID, environmentID)
	}
	if err != nil || refused {
		release()
		return func() {}, refused, err
	}
	return release, false, nil
}

// holdBindMountJoinOrWrite is holdBindMountJoin writing the refusal; false means it answered.
func (rt *Router) holdBindMountJoinOrWrite(w http.ResponseWriter, r *http.Request, name, projectID, environmentID string) (release func(), ok bool) {
	release, refused, err := rt.holdBindMountJoin(r, name, projectID, environmentID)
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return nil, false
	}
	if refused {
		writeError(w, http.StatusForbidden, msgBindMountRun)
		return nil, false
	}
	return release, true
}

var _ deploy.MountAdmitter = (*Router)(nil)

// HoldMountedApp takes the app's name lock, which every env write of the app holds from its check to its save.
func (rt *Router) HoldMountedApp(ctx context.Context, name string) (held context.Context, release func()) {
	return context.WithValue(ctx, heldNameKey{}, name), lockAppName(name)
}

// AdmitGainedMounts is checkGainedMounts with lockRunKeys held until release.
func (rt *Router) AdmitGainedMounts(ctx context.Context, next, approved store.DesiredService) (release func(), err error) {
	release = lockRunKeys()
	if err := rt.checkGainedMounts(ctx, next, approved); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// checkGainedMounts refuses host mounts the stored row lacks when a code-running key applies to next: one of its
// own that approved does not set to the same value, or one of a tier it reads. A secret's value is never part of an
// approval, so any such secret refuses. Hold the app's name lock and lockRunKeys from here to the save.
func (rt *Router) checkGainedMounts(ctx context.Context, next, approved store.DesiredService) error {
	if len(next.BindMounts) == 0 {
		return nil
	}
	stored, err := rt.apps.GetDesiredService(ctx, next.Name)
	if errors.Is(err, store.ErrServiceNotFound) {
		stored = &store.DesiredService{}
	} else if err != nil {
		return fmt.Errorf("check host mounts: load app %q: %w", next.Name, err)
	}
	if !slices.ContainsFunc(next.BindMounts, func(m store.ServiceBindMount) bool { return !slices.Contains(stored.BindMounts, m) }) {
		return nil
	}
	if holdsUnapprovedRunKey(next, approved) || attachesRunKey(next.DatabaseAttachment) || attachesRunKey(stored.DatabaseAttachment) {
		return deploy.ErrGainedMounts
	}
	tiers, err := rt.joinedTiers(ctx, stored.ProjectID, stored.EnvironmentID)
	if err == nil && next.ProjectID != stored.ProjectID {
		var target []envTier
		target, err = rt.joinedTiers(ctx, next.ProjectID, "")
		tiers = append(tiers, target...)
	}
	if err != nil {
		return fmt.Errorf("check host mounts: %w", err)
	}
	holds, err := rt.tiersHoldRunKeys(ctx, tiers...)
	if err != nil {
		return fmt.Errorf("check host mounts: %w", err)
	}
	if holds {
		return deploy.ErrGainedMounts
	}
	return nil
}

// writeGainedMounts answers a failed checkGainedMounts.
func (rt *Router) writeGainedMounts(w http.ResponseWriter, err error, name string) {
	if errors.Is(err, deploy.ErrGainedMounts) {
		writeError(w, http.StatusForbidden, deploy.GainedMountsFor(name).Error())
		return
	}
	rt.internalError(w, "api: check host mounts failed", err, slog.String("name", name))
}

func attachesRunKey(att *store.DatabaseAttachment) bool {
	return att != nil && envrules.RunsCode(att.EnvVar)
}

func holdsUnapprovedRunKey(next, approved store.DesiredService) bool {
	return slices.ContainsFunc(store.SecretEnvNames(next.SecretEnv), envrules.RunsCode) ||
		differsOnRunKey(next.Env, approved.Env) || differsOnRunKey(next.VaultEnv, approved.VaultEnv) ||
		differsOnRunKey(next.DatabaseEnv, approved.DatabaseEnv)
}

// differsOnRunKey reports a code-running key of next that approved lacks or holds with another value.
func differsOnRunKey[V comparable](next, approved map[string]V) bool {
	for k, v := range next {
		if was, ok := approved[k]; envrules.RunsCode(k) && (!ok || was != v) {
			return true
		}
	}
	return false
}

// refuseSharedRunKeys refuses code-running keys on a shared tier that an app with host mounts reads.
// Callers that go on to write hold holdRunKeys around both.
func (rt *Router) refuseSharedRunKeys(w http.ResponseWriter, r *http.Request, kind, id string, keys []string) bool {
	if !slices.ContainsFunc(keys, envrules.RunsCode) || rt.callerHasAbility(r, AbilityRoot) {
		return false
	}
	scope, ok := rt.sharedRotationScope(kind, id)
	if !ok {
		rt.internalError(w, "api: check host mounts failed", errUnknownSharedScope)
		return true
	}
	names, err := scope.consumers(r.Context())
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return true
	}
	mounts, err := rt.bindMountsOf(r.Context(), names...)
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return true
	}
	return rt.refuseBindMountRun(w, r, mounts, true)
}

// joinedTiers lists the shared tiers an app starts reading when it joins a project or environment.
func (rt *Router) joinedTiers(ctx context.Context, projectID, environmentID string) ([]envTier, error) {
	tiers := []envTier{{sharedKindEnvironment, environmentID}, {sharedKindProject, projectID}}
	if projectID == "" {
		return tiers, nil
	}
	p, err := rt.projects.GetProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("load project: %w", err)
	}
	return append(tiers, envTier{sharedKindOrganization, p.OrgID}), nil
}

// tiersHoldRunKeys reports a code-running key already stored in any of the tiers.
func (rt *Router) tiersHoldRunKeys(ctx context.Context, tiers ...envTier) (bool, error) {
	for _, t := range tiers {
		if t.id == "" {
			continue
		}
		scope, ok := rt.sharedRotationScope(t.kind, t.id)
		if !ok {
			return false, errUnknownSharedScope
		}
		vars, err := scope.sec.listAll(ctx, t.id)
		if err != nil {
			return false, fmt.Errorf("list %s env: %w", t.kind, err)
		}
		if slices.ContainsFunc(vars, func(v store.SharedEnvVar) bool { return envrules.RunsCode(v.Key) }) {
			return true, nil
		}
	}
	return false, nil
}

// bindMountJoinRefused reports that only root may move these mounts into a project or environment holding such keys.
func (rt *Router) bindMountJoinRefused(r *http.Request, mounts []store.ServiceBindMount, projectID, environmentID string) (bool, error) {
	if len(mounts) == 0 || rt.callerHasAbility(r, AbilityRoot) {
		return false, nil
	}
	tiers, err := rt.joinedTiers(r.Context(), projectID, environmentID)
	if err != nil {
		return false, err
	}
	return rt.tiersHoldRunKeys(r.Context(), tiers...)
}

// refuseBindMountJoin is bindMountJoinRefused writing the response.
func (rt *Router) refuseBindMountJoin(w http.ResponseWriter, r *http.Request, mounts []store.ServiceBindMount, projectID, environmentID string) bool {
	holds, err := rt.bindMountJoinRefused(r, mounts, projectID, environmentID)
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return true
	}
	return rt.refuseBindMountRun(w, r, mounts, holds)
}

// refuseBindMountRef gates a git deploy of ref; the source's own branch is what a push deploys anyway.
func (rt *Router) refuseBindMountRef(w http.ResponseWriter, r *http.Request, name, ref string) bool {
	mounts, err := rt.refBindMounts(r.Context(), name, ref)
	if err != nil {
		rt.internalError(w, "api: check host mounts failed", err)
		return true
	}
	return rt.refuseBindMountRun(w, r, mounts, true)
}

func (rt *Router) bindMountsOf(ctx context.Context, names ...string) ([]store.ServiceBindMount, error) {
	var out []store.ServiceBindMount
	for _, name := range names {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("load app %q: %w", name, err)
		}
		out = append(out, svc.BindMounts...)
	}
	return out, nil
}

// refBindMounts lists the host mounts a deploy of ref runs beside, none when ref is the stored branch.
func (rt *Router) refBindMounts(ctx context.Context, name, ref string) ([]store.ServiceBindMount, error) {
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return rt.bindMountsOf(ctx, name)
	}
	if err != nil {
		return nil, fmt.Errorf("load git source: %w", err)
	}
	if ref == gitSourceBranch(*gs) {
		return nil, nil
	}
	return rt.bindMountsOf(ctx, gitSourceApps(name, gs.AdditionalServices)...)
}

// gitSourceApps names every app a push to one source rebuilds with its stored mounts.
func gitSourceApps(name string, additional map[string]store.GitSourceBuild) []string {
	return append(slices.Sorted(maps.Keys(additional)), name)
}

// bindMountRequesterRefusal is the same gate for a stored requester, checked when the work runs without a request.
func (rt *Router) bindMountRequesterRefusal(ctx context.Context, mounts []store.ServiceBindMount, app, reqType, reqID string) (string, error) {
	if len(mounts) == 0 {
		return "", nil
	}
	abilities, _, ok, err := rt.principalAbilities(ctx, store.AppAutoPromote{AppName: app, EnabledByType: reqType, EnabledByID: reqID}, true)
	if err != nil {
		return "", fmt.Errorf("check requester for host mounts: %w", err)
	}
	if !ok || !hasAbility(abilities, AbilityRoot) {
		return msgBindMountRun, nil
	}
	return "", nil
}

// buildsStoredSource reports a build that repeats what a push to the connected source would build.
func (rt *Router) buildsStoredSource(ctx context.Context, name string, req triggerBuildRequest) bool {
	if rt.gitSources == nil || req.UploadHash != "" || req.SourceURL != "" || req.InlineSource != nil || len(req.Build.Args) > 0 {
		return false
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return false
	}
	return req.RepoURL == gs.RepoURL && req.Ref == gitSourceBranch(*gs) &&
		cmp.Or(req.Build.Type, spec.BuildDockerfile) == cmp.Or(gs.BuildType, spec.BuildDockerfile) &&
		req.Build.Path == gs.BuildPath && req.Build.BaseDirectory == gs.BaseDirectory
}

// updateChoosesRun reports whether a merged PUT changes code that runs inside the container.
func updateChoosesRun(req appResource, existing store.DesiredService) bool {
	if req.Image != existing.Image || req.User != existing.User || req.WorkingDir != existing.WorkingDir || !slices.Equal(req.Command, existing.Command) ||
		(req.Entrypoint != nil && !slices.Equal(req.Entrypoint, existing.Entrypoint)) {
		return true
	}
	if hooksOrZero(req.Hooks) != hooksOrZero(existing.Hooks) || probesChooseRun(req.Health, existing.Health) || envChoosesRun(req.Env, existing.Env) {
		return true
	}
	held := store.SecretEnvNames(existing.SecretEnv)
	for _, k := range req.SecretEnv {
		if envrules.RunsCode(k) && !slices.Contains(held, k) {
			return true
		}
	}
	for k, v := range req.VaultEnv {
		next, old := v.store(), existing.VaultEnv[k]
		next.Unvetted = old.Unvetted
		if envrules.RunsCode(k) && next != old {
			return true
		}
	}
	return false
}

func hooksOrZero(h *store.ServiceHooks) store.ServiceHooks {
	if h == nil {
		return store.ServiceHooks{}
	}
	return *h
}

// probesChooseRun reports a new or changed exec probe, which is a command run in the container.
func probesChooseRun(next, old *store.ServiceHealth) bool {
	execs := func(h *store.ServiceHealth) [3][]string {
		var out [3][]string
		if h == nil {
			return out
		}
		for i, p := range []*store.ServiceProbe{h.Readiness, h.Liveness, h.Startup} {
			if p != nil {
				out[i] = p.Exec
			}
		}
		return out
	}
	was := execs(old)
	for i, e := range execs(next) {
		if len(e) > 0 && !slices.Equal(e, was[i]) {
			return true
		}
	}
	return false
}

// envChoosesRun reports a set key that makes a loader or interpreter run other code. An echoed mask is no change.
func envChoosesRun(set, old map[string]string) bool {
	for k, v := range set {
		was, had := old[k]
		if envrules.RunsCode(k) && (!had || was != v) && (!had || !envredact.IsPlaceholder(v)) {
			return true
		}
	}
	return false
}

// A copy runs under a name its creator picked, so it only keeps host directories for root.
func (rt *Router) dropBindMountsUnlessRoot(r *http.Request, svc *store.DesiredService) {
	if !rt.callerHasAbility(r, AbilityRoot) {
		svc.BindMounts = nil
	}
}

// Carries stored fields the PUT body cannot express, since SaveDesiredService rewrites every column.
// secret_env and vault_env clear only on [] or {}: absent or null keeps them, so no client drops a secret binding by accident.
func preserveUnsentAppFields(desired *store.DesiredService, existing store.DesiredService, req appResource, imageChanged bool) {
	desired.DatabaseEnv = existing.DatabaseEnv
	desired.Workload, desired.PerNodeDrain, desired.InitContainers = existing.Workload, existing.PerNodeDrain, existing.InitContainers
	desired.Sidecars = existing.Sidecars
	desired.TemplateID = existing.TemplateID
	desired.Volumes = existing.Volumes
	desired.BindMounts = existing.BindMounts
	if req.Entrypoint == nil {
		desired.Entrypoint = existing.Entrypoint
	}
	desired.Runtime = existing.Runtime
	desired.PullPolicy = existing.PullPolicy
	desired.RegistryCredentialID = existing.RegistryCredentialID
	desired.DependsOn = existing.DependsOn
	desired.DependsOnHealthy = existing.DependsOnHealthy
	desired.Health = store.KeepComposeHealth(desired.Health, existing.Health)
	// Grants follow the template's own image and command; either changing drops them.
	if !imageChanged && slices.Equal(desired.Command, existing.Command) && slices.Equal(desired.Entrypoint, existing.Entrypoint) {
		desired.GrantedCaps = existing.GrantedCaps
		if desired.Port != existing.Port || !slices.Equal(desired.PublishedPorts, existing.PublishedPorts) {
			desired.GrantedCaps = withoutHostGrants(existing.GrantedCaps)
		}
	}
	if !imageChanged {
		desired.ImageID, desired.ImageIDRef = existing.ImageID, existing.ImageIDRef
	}
	desired.VaultEnv = existing.VaultEnv
	if req.VaultEnv != nil {
		desired.VaultEnv = make(map[string]store.VaultEnvRef, len(req.VaultEnv))
		for k, v := range req.VaultEnv {
			desired.VaultEnv[k] = v.store()
		}
	}
	if req.SecretEnv == nil {
		desired.SecretEnv = existing.SecretEnv
		return
	}
	required := make(map[string]bool, len(existing.SecretEnv))
	for _, ref := range existing.SecretEnv {
		required[ref.Name] = ref.Required
	}
	refs := store.SecretEnvRefsFromNames(unionSecretEnvNames(req.SecretEnv, nil))
	for i := range refs {
		refs[i].Required = required[refs[i].Name]
	}
	desired.SecretEnv = refs
}

// withoutHostGrants drops host network and device tokens, which are only valid for the ports they were approved with.
func withoutHostGrants(caps []string) []string {
	var out []string
	for _, g := range caps {
		if !dockerguard.IsHostNetworkGrant(g) && !dockerguard.IsDeviceGrant(g) {
			out = append(out, g)
		}
	}
	return out
}

// reservedLabels are the labels only the platform may set.
func reservedLabels(labels map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range labels {
		if strings.HasPrefix(k, spec.ReservedLabelPrefix) {
			out[k] = v
		}
	}
	return out
}

// withoutStoredLabels drops keys a client echoed back unchanged from stored.
func withoutStoredLabels(labels, stored map[string]string) map[string]string {
	if len(stored) == 0 {
		return labels
	}
	out := maps.Clone(labels)
	maps.DeleteFunc(out, func(k, v string) bool {
		s, ok := stored[k]
		return ok && s == v
	})
	return out
}

func withStoredLabels(labels, stored map[string]string) map[string]string {
	if len(stored) == 0 {
		return labels
	}
	out := make(map[string]string, len(labels)+len(stored))
	maps.Copy(out, labels)
	maps.Copy(out, stored)
	return out
}
