package api

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// serviceEnvPatcher is the env-only compare-and-set write behind the domain
// re-render. *store.DB provides it.
type serviceEnvPatcher interface {
	PatchServiceEnv(ctx context.Context, name string, expect, set map[string]string) ([]string, error)
}

// domainEnvReport lists members whose env could not be re-rendered because
// the caller may not deploy them. Names are limited to what the caller may
// read; the rest are only counted.
type domainEnvReport struct {
	Skipped       []string
	SkippedHidden int
}

// envPatch is one member's pending re-render: Expect holds the stored value
// each key must still have, Set the new one.
type envPatch struct {
	Name        string
	Expect, Set map[string]string
	Kept        []string
}

// legacyURLKey matches env names that older stored revisions filled with a
// full URL through ${SERVICE_FQDN_*} (FQDN used to resolve to a URL).
var legacyURLKey = lazyre.New(`(?i)(url|uri|urls|origin|origins|endpoint|url_root)$|^(domain_client|domain_server|woodpecker_host|uptime_app_client_host)$`)

// rerenderDomainEnv re-resolves SERVICE_FQDN and SERVICE_URL env values of
// the compose app owning serviceName after its domains changed from before,
// then recreates the members whose env moved. Best effort: a domain edit
// that already landed is never failed by it. Members the caller may not
// deploy are left untouched and reported, since this path restarts them.
func (rt *Router) rerenderDomainEnv(r *http.Request, serviceName string, before []string) domainEnvReport {
	var report domainEnvReport
	ctx := r.Context()
	revs := rt.composeRevisionStore()
	patcher, ok := rt.apps.(serviceEnvPatcher)
	if revs == nil || rt.appGroups == nil || !ok {
		return report
	}
	svc, err := rt.apps.GetDesiredService(ctx, serviceName)
	if err != nil || svc.AppID == "" {
		return report
	}
	rev, err := revs.GetComposeRevision(ctx, svc.AppID, 0)
	if err != nil {
		return report
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, svc.AppID)
	if err != nil {
		rt.logger.Warn("api: rerender domain env: list members failed", slog.String("app", svc.AppID), slog.String("error", err.Error()))
		return report
	}
	principal, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.logger.Warn("api: rerender domain env: resolve caller failed", slog.String("error", err.Error()))
		return report
	}
	var webKeys []string
	for _, m := range members {
		if m.Port != 0 {
			webKeys = append(webKeys, strings.TrimPrefix(m.Name, svc.AppID+"-"))
		}
	}
	patches, err := rerenderMemberEnv(rev, svc.AppID, members, serviceName, before, rt.publicURLFunc(ctx), rt.composeAutoHosts(ctx, svc.AppID, webKeys))
	if err != nil {
		rt.logger.Warn("api: rerender domain env failed", slog.String("app", svc.AppID), slog.String("error", err.Error()))
		return report
	}
	// The save below sets the env latch, so what was latched before it is read here.
	dirty := make(map[string]bool, len(members))
	for _, m := range members {
		dirty[m.Name] = m.EnvDirty
	}
	for _, p := range patches {
		for _, k := range p.Kept {
			rt.logger.Info("api: rerender domain env: key edited by hand, left as is", slog.String("service", p.Name), slog.String("key", k))
		}
		if len(p.Set) == 0 {
			continue
		}
		if !principal.allowed(AbilityDeploy, p.Name) {
			rt.logger.Info("api: rerender domain env: member skipped, caller lacks deploy", slog.String("service", p.Name))
			if principal.allowed(AbilityRead, p.Name) {
				report.Skipped = append(report.Skipped, p.Name)
			} else {
				report.SkippedHidden++
			}
			continue
		}
		// A sibling's domain edit must not rewrite or restart a protected member.
		if why := rt.appProtectedReason(ctx, p.Name); why != "" {
			rt.noteLockSkip(ctx, p.Name, "Env update after a domain change skipped", why)
			if principal.allowed(AbilityRead, p.Name) {
				report.Skipped = append(report.Skipped, p.Name)
			} else {
				report.SkippedHidden++
			}
			continue
		}
		applied, err := patcher.PatchServiceEnv(ctx, p.Name, p.Expect, p.Set)
		if err != nil {
			rt.logger.Error("api: rerender domain env: save failed", slog.String("service", p.Name), slog.String("error", err.Error()))
			continue
		}
		if len(applied) == 0 {
			continue
		}
		rt.auditDomainRerender(r, p.Name, applied)
		set := make(map[string]string, len(applied))
		for _, k := range applied {
			set[k] = p.Set[k]
		}
		// The sibling's own saved changes are not part of this edit, so they stay pending.
		if err := rt.restartWithEnv(ctx, p.Name, dirty[p.Name], p.Expect, set, nil); err != nil {
			rt.logger.Error("api: rerender domain env: recreate failed", slog.String("service", p.Name), slog.String("error", err.Error()))
		}
	}
	return report
}

// composeAutoHosts maps each of keys to the automatic hostname its member
// answers on, nothing when automatic addresses are off or unavailable.
func (rt *Router) composeAutoHosts(ctx context.Context, appID string, keys []string) map[string]string {
	out := map[string]string{}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil || s.FallbackDomainsDisabled || len(keys) == 0 {
		return out
	}
	resolver := rt.fallbackResolver(ctx)
	for _, key := range keys {
		if h, ok := resolver.Domain(appID + "-" + key); ok {
			out[key] = h
		}
	}
	return out
}

// composeRuntimeDomains is what SERVICE_URL and SERVICE_FQDN resolve to for
// services the file gives no domain: the member's own domain, else its
// automatic address.
func (rt *Router) composeRuntimeDomains(ctx context.Context, appID string, file *compose.File, previous []store.DesiredService) map[string]string {
	var webKeys []string
	for key, svc := range file.Services {
		if len(svc.Ports) > 0 {
			webKeys = append(webKeys, key)
		}
	}
	out := rt.composeAutoHosts(ctx, appID, webKeys)
	for _, m := range previous {
		if len(m.Domains) > 0 {
			out[strings.TrimPrefix(m.Name, appID+"-")] = m.Domains[0]
		}
	}
	return out
}

// specRuntimeDomains is composeRuntimeDomains for a spec deploy, which names
// its compose services only once the repo is read.
func (rt *Router) specRuntimeDomains(ctx context.Context, appID string) func([]string) map[string]string {
	return func(webKeys []string) map[string]string {
		out := rt.composeAutoHosts(ctx, appID, webKeys)
		for _, key := range webKeys {
			svc, err := rt.apps.GetDesiredService(ctx, appID+"-"+key)
			if err == nil && svc != nil && len(svc.Domains) > 0 {
				out[key] = svc.Domains[0]
			}
		}
		return out
	}
}

// auditDomainRerender records env keys (names only, never values) rewritten
// and the restart that followed a domain edit.
func (rt *Router) auditDomainRerender(r *http.Request, member string, keys []string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: "DOMAIN_ENV_RERENDER",
		Path:       "/api/v1/apps/" + member + "/domains#env-rerender:" + strings.Join(keys, ","),
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: domain rerender audit save failed", slog.String("error", err.Error()), slog.String("service", member))
	}
}

// rerenderMemberEnv returns, per member, the domain-derived env values that
// move once the stored compose body is resolved against the current domains.
// A key is patched only if its stored value still equals what the previous
// domains (edited member had before) rendered, so hand edits are kept, and
// only if it resolves fully. Only keys built purely from FQDN or URL tokens
// are touched and nothing is generated or persisted. autoHosts is, per service
// key, the automatic hostname a member without a domain answers on.
func rerenderMemberEnv(rev store.ComposeRevision, appID string, members []store.DesiredService, edited string, before []string, urlFor func(string) string, autoHosts ...map[string]string) ([]envPatch, error) {
	raw, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		return nil, err
	}
	auto := map[string]string{}
	if len(autoHosts) > 0 {
		auto = autoHosts[0]
	}
	domains := func(prev, withAuto bool) map[string]string {
		out := map[string]string{}
		for _, m := range members {
			ds := m.Domains
			if prev && m.Name == edited {
				ds = before
			}
			key := strings.TrimPrefix(m.Name, appID+"-")
			if len(ds) > 0 {
				out[key] = ds[0]
			} else if h := auto[key]; withAuto && h != "" {
				out[key] = h
			}
		}
		return out
	}
	cur, curUnres, err := renderDomainEnv(rev, domains(false, true), urlFor)
	if err != nil {
		return nil, err
	}
	old, _, err := renderDomainEnv(rev, domains(true, true), urlFor)
	if err != nil {
		return nil, err
	}
	// Values stored before SERVICE_URL carried the port are not hand edits.
	portless, _, err := renderDomainEnv(rev, domains(true, true), nil)
	if err != nil {
		return nil, err
	}

	// Nor are the file defaults stored before a member got its automatic address.
	defaults, _, err := renderDomainEnv(rev, domains(true, false), urlFor)
	if err != nil {
		return nil, err
	}

	var out []envPatch
	for _, m := range members {
		key := strings.TrimPrefix(m.Name, appID+"-")
		p := envPatch{Name: m.Name, Expect: map[string]string{}, Set: map[string]string{}}
		for envKey, tmpl := range raw.Services[key].Environment {
			if !onlyDomainVars(tmpl) || curUnres[key+"\x00"+envKey] {
				continue
			}
			val, ok := cur[key][envKey]
			if !ok || m.Env[envKey] == val {
				continue
			}
			prev, prevOK := old[key][envKey]
			stored, has := m.Env[envKey]
			if !has {
				continue
			}
			def, hasDef := defaults[key][envKey]
			if !prevOK || (stored != prev && stored != portless[key][envKey] && (!hasDef || stored != def)) {
				p.Kept = append(p.Kept, envKey)
				continue
			}
			p.Expect[envKey] = stored
			p.Set[envKey] = val
		}
		if len(p.Set)+len(p.Kept) > 0 {
			sort.Strings(p.Kept)
			out = append(out, p)
		}
	}
	return out, nil
}

// renderDomainEnv resolves the stored body against the given per-service
// domains and returns each service's env plus the (service, key) pairs left
// unresolved.
func renderDomainEnv(rev store.ComposeRevision, runtime map[string]string, urlFor func(string) string) (map[string]compose.Environment, map[string]bool, error) {
	file, err := compose.Parse([]byte(rev.Compose))
	if err != nil {
		return nil, nil, err
	}
	if _, err := file.ApplyProfiles(rev.Profiles); err != nil {
		return nil, nil, err
	}
	// The install-time x-levelrail-domains block is stale after an edit;
	// the members' domains are the source of truth.
	file.Domains = nil
	file.RuntimeDomains = runtime
	file.PublicURL = urlFor
	for svcKey, svc := range file.Services {
		for envKey, tmpl := range svc.Environment {
			if legacyURLKey.MatchString(envKey) && isWholeFQDNToken(tmpl) {
				svc.Environment[envKey] = strings.Replace(tmpl, "SERVICE_FQDN", "SERVICE_URL", 1)
			}
		}
		file.Services[svcKey] = svc
	}
	// Other values are never read here, and a ${V:?m} in one must not abort the rerender.
	for _, svc := range file.Services {
		for envKey, tmpl := range svc.Environment {
			if !onlyDomainVars(tmpl) {
				delete(svc.Environment, envKey)
			}
		}
	}
	noGen := func(string, string, int) (string, error) { return "", nil }
	noPersist := func(string, string, string) error { return nil }
	_, unresolved, err := compose.ResolveMagicVars(file, noGen, noPersist)
	if err != nil {
		return nil, nil, err
	}
	unres := map[string]bool{}
	for _, u := range unresolved {
		unres[u.Service+"\x00"+u.EnvKey] = true
	}
	envs := make(map[string]compose.Environment, len(file.Services))
	for k, svc := range file.Services {
		envs[k] = svc.Environment
	}
	return envs, unres, nil
}

func isWholeFQDNToken(tmpl string) bool {
	vars := compose.FindMagicVars(tmpl)
	return len(vars) == 1 && vars[0].Token == tmpl && vars[0].Kind == "FQDN"
}

// onlyDomainVars is true when tmpl has at least one domain token and
// no other magic var, so a re-render cannot touch a generated secret.
func onlyDomainVars(tmpl string) bool {
	vars := compose.FindMagicVars(tmpl)
	for _, v := range vars {
		if !v.IsDomain() {
			return false
		}
	}
	return len(vars) > 0
}
