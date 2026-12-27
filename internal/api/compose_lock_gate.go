package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// lockedMember is one protected stack member an action would touch, and what would happen to it.
type lockedMember struct{ name, reason, effect string }

// writeLockedMembers refuses with the same status and code as refuseIfProtected, naming every member at once.
func writeLockedMembers(w http.ResponseWriter, members []lockedMember) {
	// ref: ec55592b107a
	what := make([]string, len(members))
	unlock := make([]string, len(members))
	for i, m := range members {
		what[i] = m.name + " " + m.effect + " (" + m.reason + ")"
		unlock[i] = "apps unprotect " + m.name
	}
	if slices.ContainsFunc(members, func(m lockedMember) bool { return m.reason == store.KeepFilesHeldReason }) {
		writeCodedError(w, http.StatusConflict, "files_held", "nothing was changed: "+strings.Join(what, ", "))
		return
	}
	writeCodedError(w, http.StatusLocked, "app_locked", "app is protected: "+strings.Join(what, ", ")+"; nothing was changed, unprotect it first (CLI: "+strings.Join(unlock, ", ")+")")
}

// composeMemberLocks maps each protected member to its reason. One unreadable lock fails the whole read.
func (rt *Router) composeMemberLocks(ctx context.Context, members []store.DesiredService) (map[string]string, error) {
	locks := map[string]string{}
	for _, m := range members {
		p, err := rt.appLock(ctx, m.Name)
		if err != nil {
			return nil, err
		}
		if p != nil {
			locks[m.Name] = p.Reason
		}
	}
	return locks, nil
}

// composeLockedNames lists the protected members of a stack, for the views that plan a deploy.
func (rt *Router) composeLockedNames(ctx context.Context, app string) ([]string, error) {
	if rt.appGroups == nil {
		return nil, nil
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, app)
	if err != nil {
		return nil, err
	}
	locks, err := rt.composeMemberLocks(ctx, members)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(locks)), nil
}

// refuseLockedRecreate refuses a stack redeploy that would recreate a protected member.
func (rt *Router) refuseLockedRecreate(w http.ResponseWriter, r *http.Request, app string, targets []store.DesiredService) bool {
	locks, err := rt.composeMemberLocks(r.Context(), targets)
	if err != nil {
		rt.internalError(w, "api: compose: check member protection failed", err, slog.String("app", app))
		return true
	}
	var hit []lockedMember
	for _, t := range targets {
		if reason, ok := locks[t.Name]; ok {
			hit = append(hit, lockedMember{t.Name, reason, "would be recreated"})
		}
	}
	if len(hit) == 0 {
		return false
	}
	writeLockedMembers(w, hit)
	return true
}

// composeLockInput is what a compose deploy knows about its members before it writes anything.
type composeLockInput struct {
	app            string
	previous, next []store.DesiredService
	secretEnv      map[string][]string
	pending        *pendingComposeSecrets
	templateID     string
	preview        *composePreview
	// noCaller is a git deploy nobody watches, so a refusal also goes on the timeline of each member.
	noCaller bool
}

// composeLockGate refuses a deploy that would change or remove a protected member. It returns the names of the
// protected members the deploy leaves as they are, which the caller must then not write.
func (rt *Router) composeLockGate(w http.ResponseWriter, r *http.Request, in composeLockInput) (map[string]bool, bool) {
	ctx := r.Context()
	fail := func(err error) (map[string]bool, bool) {
		rt.internalError(w, "api: deploy compose: check member protection failed", err, slog.String("app", in.app))
		return nil, false
	}
	locks, err := rt.composeMemberLocks(ctx, in.previous)
	if err != nil {
		return fail(err)
	}
	if len(locks) == 0 {
		return nil, true
	}
	untouched := map[string]bool{}
	var hit []lockedMember
	for _, prev := range in.previous {
		reason, locked := locks[prev.Name]
		if !locked {
			continue
		}
		i := slices.IndexFunc(in.next, func(s store.DesiredService) bool { return s.Name == prev.Name })
		if i < 0 {
			hit = append(hit, lockedMember{prev.Name, reason, "would be removed"})
			continue
		}
		next := rt.composeLockPreview(ctx, in, prev, in.next[i])
		changed := composeLockedChanges(prev, next)
		secretsDiffer, err := rt.composeLockSecretsDiffer(ctx, in.pending, prev, next)
		if err != nil {
			return fail(err)
		}
		if secretsDiffer {
			changed = append(changed, "secret values")
		}
		if len(changed) > 0 {
			hit = append(hit, lockedMember{prev.Name, reason, "would change: " + strings.Join(changed, ", ")})
			continue
		}
		untouched[prev.Name] = true
	}
	if len(hit) > 0 {
		if in.noCaller {
			for _, m := range hit {
				rt.noteLockSkip(ctx, m.name, "Automatic stack deploy refused", m.name+" "+m.effect+" ("+m.reason+")")
			}
		}
		writeLockedMembers(w, hit)
		return nil, false
	}
	return untouched, true
}

// composeLockPreview is next as this deploy would save it: the later steps that fill in secrets, template
// limits and first boot waits are applied to a copy.
func (rt *Router) composeLockPreview(ctx context.Context, in composeLockInput, prev, next store.DesiredService) store.DesiredService {
	key := strings.TrimPrefix(next.Name, in.app+"-")
	next.SecretEnv = append(slices.Clone(next.SecretEnv), store.SecretEnvRefsFromNames(in.secretEnv[key])...)
	if in.preview != nil && in.preview.mail != nil {
		catchPreviewMailService(&next, in.preview.mail.shared)
	}
	if next.Health != nil {
		h := *next.Health
		next.Health = &h
	}
	if in.templateID != "" && prev.Resources != nil && prev.Resources.MemoryBytes > 0 && (next.Resources == nil || next.Resources.MemoryBytes == 0) {
		var res store.ServiceResources
		if next.Resources != nil {
			res = *next.Resources
		}
		res.MemoryBytes = prev.Resources.MemoryBytes
		next.Resources = &res
	}
	one := []store.DesiredService{next}
	rt.applyFirstBootTimeout(ctx, in.templateID, one)
	return one[0]
}

type lockField struct{ name, value string }

// composeLockFields lists what a compose save writes on a member, in one normal form so that an empty
// value and a missing one are equal.
func composeLockFields(s store.DesiredService) []lockField {
	replicas, strategy, bind := s.Replicas, s.Strategy, s.BindAddress
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	if strategy == "" {
		strategy = store.DefaultDeployStrategy
	}
	if bind == "" {
		bind = store.DefaultBindAddress
	}
	ports := slices.Clone(s.PublishedPorts)
	for i := range ports {
		ports[i].Protocol = ports[i].EffectiveProtocol()
	}
	secretEnv := make([]string, 0, len(s.SecretEnv))
	for _, ref := range s.SecretEnv {
		secretEnv = append(secretEnv, ref.Name)
	}
	databaseEnv := maps.Clone(s.DatabaseEnv)
	for k, ref := range databaseEnv {
		// The instance id is stamped by the store on save.
		ref.Instance = ""
		databaseEnv[k] = ref
	}
	return []lockField{
		{"image", lockJSON([]string{s.Image, s.PullPolicy, s.RegistryCredentialID})},
		{"env", lockJSON(s.Env) + lockSet(secretEnv) + lockJSON(databaseEnv) + lockJSON(s.VaultEnv)},
		{"labels", lockJSON(s.Labels)},
		{"command", lockJSON(s.Command) + lockJSON(s.Entrypoint)},
		{"user", lockJSON([]string{s.User, s.WorkingDir})},
		{"ports", lockJSON(s.Port) + lockJSON(s.HostPort) + bind + lockJSON(ports)},
		{"domains", lockSet(s.Domains) + lockSet(s.InternalDNSNames)},
		{"volumes", lockJSON(s.Volumes) + lockJSON(s.BindMounts)},
		{"resources", lockPtr(s.Resources)},
		{"health check", lockPtr(s.Health)},
		{"hooks", lockPtr(s.Hooks)},
		{"egress policy", lockPtr(s.Egress)},
		{"runtime options", lockPtr(s.Runtime) + lockSet(s.GrantedCaps)},
		{"start order", lockSet(s.DependsOn) + lockSet(s.DependsOnHealthy)},
		{"rollout", lockJSON([]string{strategy, s.Workload, s.PerNodeDrain}) + lockJSON(replicas)},
		{"placement rules", lockRaw(s.Tolerations) + lockRaw(s.Affinity)},
		{"extra containers", lockJSON(s.InitContainers) + lockJSON(s.Sidecars)},
	}
}

// composeLockedChanges names the parts of a protected member that saving next would change.
func composeLockedChanges(prev, next store.DesiredService) []string {
	var out []string
	before, after := composeLockFields(prev), composeLockFields(next)
	for i := range before {
		if before[i].value != after[i].value {
			out = append(out, before[i].name)
		}
	}
	// The store keeps the files when the compose file names none.
	if next.Files != nil && (composeFilesChanged(prev, next) || !maps.Equal(composeSecretFileModes(prev), composeSecretFileModes(next))) {
		out = append(out, "files")
	}
	if prev.Image == next.Image && next.LocalImageID() != "" && prev.LocalImageID() != next.LocalImageID() {
		out = append(out, "image build")
	}
	return out
}

func composeSecretFileModes(s store.DesiredService) map[string]string {
	out := map[string]string{}
	for _, f := range s.Files {
		if f.Secret {
			out[f.Path] = f.Mode
		}
	}
	return out
}

// composeLockSecretsDiffer reports whether this deploy would store another secret value or secret file on a member.
func (rt *Router) composeLockSecretsDiffer(ctx context.Context, pending *pendingComposeSecrets, prev, next store.DesiredService) (bool, error) {
	for _, it := range pending.items {
		if it.namespace != next.Name {
			continue
		}
		if err := secrets.AppNamespace(it.namespace); err != nil {
			return false, err
		}
		stored, err := rt.composeSecrets.Resolve(ctx, it.namespace, it.key)
		if errors.Is(err, secrets.ErrValueNotFound) || (err == nil && stored != it.value) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}
	hashes := map[string]string{}
	for _, f := range prev.Files {
		if f.Secret {
			hashes[f.Path] = f.Hash
		}
	}
	for _, f := range next.Files {
		// A redacted body in a stored revision means the value that is already there.
		if f.Secret && f.Content != compose.RedactedSecretMarker && hashes[f.Path] != store.FileContentHash(next.Name, f.Path, f.Content) {
			return true, nil
		}
	}
	return false, nil
}

// refuseLockedPins refuses a deploy that would move an otherwise unchanged protected member to another node.
func (rt *Router) refuseLockedPins(w http.ResponseWriter, r *http.Request, app string, previous []store.DesiredService, untouched map[string]bool, pins map[string]string) bool {
	var hit []lockedMember
	for _, p := range previous {
		pin, pinned := pins[p.Name]
		if !untouched[p.Name] || !pinned || rt.canonicalNodeID(pin) == rt.canonicalNodeID(p.NodeID) {
			continue
		}
		lock, err := rt.appLock(r.Context(), p.Name)
		if err != nil {
			rt.internalError(w, "api: deploy compose: check member protection failed", err, slog.String("app", app))
			return true
		}
		if lock != nil {
			hit = append(hit, lockedMember{p.Name, lock.Reason, "would move to another node"})
		}
	}
	if len(hit) == 0 {
		return false
	}
	writeLockedMembers(w, hit)
	return true
}

// withoutMembers returns services minus the named ones, as a new slice.
func withoutMembers(services []store.DesiredService, names map[string]bool) []store.DesiredService {
	return slices.DeleteFunc(slices.Clone(services), func(s store.DesiredService) bool { return names[s.Name] })
}

func (p *pendingComposeSecrets) dropNamespaces(names map[string]bool) {
	p.items = slices.DeleteFunc(p.items, func(it pendingComposeSecret) bool { return names[it.namespace] })
}

// composePruneKept says why prune must keep a member that left the file. The deploy was refused earlier if the
// lock existed then, so this catches one that was set, or became unreadable, while the deploy ran.
func (rt *Router) composePruneKept(ctx context.Context, app, member string) bool {
	why := rt.appProtectedReason(ctx, member)
	if why == "" {
		return false
	}
	rt.logger.Warn("api: deploy compose: protected service kept", slog.String("app", app), slog.String("service", member), slog.String("why", why))
	rt.noteLockSkip(ctx, member, "Kept after it left the compose file", why)
	return true
}

func composeKeptNotice(kept []string) composeNoticeResult {
	return composeNoticeResult{Level: "warning", Message: "kept although the compose file no longer has them, because they are protected: " + strings.Join(kept, ", ")}
}

// fillComposeLocks marks the protected members of a stack view. An unreadable lock shows as protected.
func (rt *Router) fillComposeLocks(ctx context.Context, services []composeServiceStatus) {
	for i := range services {
		if why := rt.appProtectedReason(ctx, services[i].Name); why != "" {
			services[i].Protected = true
			services[i].ProtectedReason = strings.TrimPrefix(why, "app is protected: ")
		}
	}
}

func lockJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	if s := string(b); s != "null" && s != "[]" && s != "{}" {
		return s
	}
	return "-"
}

func lockPtr[T any](p *T) string {
	if p == nil || reflect.ValueOf(*p).IsZero() {
		return "-"
	}
	return lockJSON(p)
}

func lockRaw(raw json.RawMessage) string {
	if s := string(raw); s != "" && s != "null" && s != "[]" && s != "{}" {
		return s
	}
	return "-"
}

func lockSet(in []string) string {
	s := slices.Clone(in)
	slices.Sort(s)
	return lockJSON(slices.Compact(s))
}
