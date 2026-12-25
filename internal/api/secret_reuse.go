package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretreuse"
	"github.com/glincker/levelrail/internal/secretrotation"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// secretReuseStepUpScope is the step-up scope of a comparison. A colon is never part of an app name.
	secretReuseStepUpScope   = "secrets:reuse"
	defaultSecretReuseMinLen = 12

	secretReuseCodeAccess      = "secret_reuse_access"     //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	secretReuseCodeGone        = "secret_reuse_group_gone" //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	secretReuseCodePlanChanged = "secret_reuse_plan_changed"

	auditActionSecretReuseFind = "secret.reuse_find"
)

// secretReuseStore is what the finder and its two fixes need; *store.DB has it.
type secretReuseStore interface {
	secretCiphertextReader
	IsPreviewService(ctx context.Context, service string) (bool, error)
	ListAppBrokers(ctx context.Context, app string) ([]store.AppBroker, error)
	SecretShareBlock(ctx context.Context, app, key string) (string, error)
	SecretReplaceBlock(ctx context.Context, app, key string) (string, error)
	CreateSharedSecret(ctx context.Context, kind, id, key string, ciphertext []byte) error
	DropSharedSecret(ctx context.Context, kind, id, key string, ciphertext []byte, holders []string) error
	MoveSecretToShared(ctx context.Context, m store.SecretShareMove) error
	ReplaceSecretValueIf(ctx context.Context, app, key string, old, next []byte) (bool, error)
}

// reuseCopy is one app's stored secret. The value never leaves the request.
type reuseCopy struct {
	svc   store.DesiredService
	key   string
	value string
}

// reuseProject is one project's comparison. Values are never compared across projects.
type reuseProject struct {
	id, name string
	// apps are compared; previews only matter as apps that would receive a shared secret.
	apps, previews []store.DesiredService
	copies         map[secretreuse.Member]reuseCopy
	groups         [][]secretreuse.Member
	envs           map[string]store.Environment
}

// secretReuseCall is what every route of this feature checks first.
type secretReuseCall struct {
	st     secretReuseStore
	caller *refCaller
	actor  accessActor
}

// startSecretReuse applies the same policy as a reveal, once, and refuses agents: the path
// names no app, so the agent limits per app never see this request.
func (rt *Router) startSecretReuse(w http.ResponseWriter, r *http.Request, proof *apiclient.StepUpProof) (*secretReuseCall, bool) {
	// ref: 2a9c1e715db7
	noStore(w)
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: secret reuse: resolve caller", err)
		return nil, false
	}
	if rt.callerIsAgent(r) || isAgentToken(rec) || agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, "comparing secrets is not available to agent tokens")
		return nil, false
	}
	st, ok := rt.apps.(secretReuseStore)
	if !ok || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return nil, false
	}
	var given *stepUpProof
	if proof != nil {
		given = &stepUpProof{Password: proof.Password, Code: proof.Code, RecoveryCode: proof.RecoveryCode}
	}
	if _, ok := rt.authorizeReveal(w, r, secretReuseStepUpScope, stepUpActionReveal, given, revealOptions{}); !ok {
		return nil, false
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: secret reuse: resolve caller", err)
		return nil, false
	}
	return &secretReuseCall{st: st, caller: caller, actor: rt.accessActor(r)}, true
}

// reuseAppNames are the names access rules and locks of svc are kept under: its own, and the compose app it is part of.
func reuseAppNames(svc store.DesiredService) []string {
	if svc.AppID == "" || svc.AppID == svc.Name {
		return []string{svc.Name}
	}
	return []string{svc.Name, svc.AppID}
}

func (rt *Router) reuseAllowed(ctx context.Context, c *refCaller, ability string, svc store.DesiredService) (bool, error) {
	for _, name := range reuseAppNames(svc) {
		if ok, err := rt.refAllowed(ctx, c, ability, appRef(name)); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// mayCompareSecrets is the per app half of a reveal: read access to its secrets and not write-only.
func (rt *Router) mayCompareSecrets(ctx context.Context, c *refCaller, svc store.DesiredService) (bool, error) {
	ok, err := rt.reuseAllowed(ctx, c, AbilityReadSensitive, svc)
	if err != nil || !ok {
		return false, err
	}
	for _, name := range reuseAppNames(svc) {
		if settings, ok := rt.envSettingsFor(ctx, name); !ok || settings.SecretsWriteOnly {
			return false, nil
		}
	}
	return true, nil
}

func (rt *Router) reuseAppLocked(ctx context.Context, svc store.DesiredService) (bool, error) {
	for _, name := range reuseAppNames(svc) {
		lock, err := rt.appLock(ctx, name)
		if err != nil {
			return false, fmt.Errorf("check app lock: %w", err)
		}
		if lock != nil {
			return true, nil
		}
	}
	return false, nil
}

// loadReuseProjects compares the named project, or every project the caller may compare.
// It writes the refusal for a named one.
func (rt *Router) loadReuseProjects(w http.ResponseWriter, r *http.Request, call *secretReuseCall, project string) ([]*reuseProject, bool) {
	ctx := r.Context()
	fail := func(err error) ([]*reuseProject, bool) {
		rt.internalError(w, "api: secret reuse: compare failed", err)
		return nil, false
	}
	var projects []store.Project
	if project != "" {
		p, err := rt.lookupProjectRef(ctx, project)
		if err != nil && !errors.Is(err, store.ErrProjectNotFound) && !errors.Is(err, errProjectAmbiguous) {
			return fail(err)
		}
		visible := false
		if err == nil {
			if visible, err = rt.refAllowed(ctx, call.caller, AbilityRead, projectRef(p.ID)); err != nil {
				return fail(err)
			}
		}
		if !visible {
			writeError(w, http.StatusNotFound, "project not found")
			return nil, false
		}
		projects = []store.Project{p}
	} else {
		all, err := rt.projects.ListProjects(ctx)
		if err != nil {
			return fail(err)
		}
		// Apps outside any project are compared with each other.
		projects = slices.Concat(all, []store.Project{{}})
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fail(err)
	}
	out := []*reuseProject{}
	for _, p := range projects {
		mine := slices.DeleteFunc(slices.Clone(services), func(s store.DesiredService) bool { return s.ProjectID != p.ID })
		loaded, allowed, err := rt.loadReuseProject(ctx, call, p, mine)
		if err != nil {
			return fail(err)
		}
		if allowed {
			out = append(out, loaded)
		} else if project != "" {
			writeCodedError(w, http.StatusForbidden, secretReuseCodeAccess, "you can compare the secrets of a project only when you may reveal them in every app of it")
			return nil, false
		}
	}
	return out, true
}

// loadReuseProject compares one project. Access is decided before any value is read and never
// depends on one, so neither a hidden group nor a refusal says anything about a value.
func (rt *Router) loadReuseProject(ctx context.Context, call *secretReuseCall, p store.Project, services []store.DesiredService) (*reuseProject, bool, error) {
	out := &reuseProject{id: p.ID, name: p.Name, copies: map[secretreuse.Member]reuseCopy{}, envs: map[string]store.Environment{}}
	var envIDs []string
	for _, svc := range services {
		preview, err := call.st.IsPreviewService(ctx, svc.Name)
		if err != nil {
			return nil, false, err
		}
		if preview {
			out.previews = append(out.previews, svc)
			continue
		}
		ok, err := rt.mayCompareSecrets(ctx, call.caller, svc)
		if err != nil || !ok {
			return nil, false, err
		}
		out.apps = append(out.apps, svc)
		if svc.EnvironmentID != "" && !slices.Contains(envIDs, svc.EnvironmentID) {
			envIDs = append(envIDs, svc.EnvironmentID)
		}
	}
	if len(envIDs) > 0 && rt.environments != nil {
		envs, err := rt.environments.GetEnvironmentsByIDs(ctx, envIDs)
		if err != nil {
			return nil, false, fmt.Errorf("load environments: %w", err)
		}
		out.envs = envs
	}
	grouper, err := secretreuse.New(rt.settingInt(ctx, runtimesettings.KeySecretsReuseMinLength, defaultSecretReuseMinLen))
	if err != nil {
		return nil, false, err
	}
	keys := map[string]bool{}
	for _, svc := range out.apps {
		copies, err := rt.readReuseCopies(ctx, svc)
		if err != nil {
			return nil, false, err
		}
		for _, c := range copies {
			m := secretreuse.Member{App: svc.Name, Key: c.key}
			if grouper.Add(m, c.value) {
				out.copies[m], keys[c.key] = c, true
			}
		}
	}
	if err := rt.addSharedMembers(ctx, call, out, grouper, keys); err != nil {
		return nil, false, err
	}
	out.groups = grouper.Groups()
	return out, true, nil
}

// readReuseCopies reads the secrets svc itself stores and really runs with.
func (rt *Router) readReuseCopies(ctx context.Context, svc store.DesiredService) ([]reuseCopy, error) {
	if secrets.AppNamespace(svc.Name) != nil || len(svc.SecretEnv) == 0 {
		return nil, nil
	}
	// A database keeps its credentials under its own name, so a shared name is ambiguous.
	if rt.databases != nil {
		if _, err := rt.databases.GetDesiredDatabase(ctx, svc.Name); err == nil {
			return nil, nil
		} else if !errors.Is(err, store.ErrDatabaseNotFound) {
			return nil, fmt.Errorf("check database name: %w", err)
		}
	}
	owned, err := rt.modelOwnedEnv(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	var out []reuseCopy
	for _, key := range store.SecretEnvNames(svc.SecretEnv) {
		if owned[key] || secretrotation.IsPreviousKey(key) || linkedEnvKey(svc, key) {
			continue
		}
		value, err := rt.secrets.Resolve(ctx, svc.Name, key)
		if errors.Is(err, secrets.ErrValueNotFound) {
			continue
		}
		if err != nil {
			rt.logger.Warn("api: secret reuse: a secret was left out", slog.String("name", svc.Name), slog.String("key", key), slog.String("error", err.Error()))
			continue
		}
		if envredact.IsPlaceholder(value) || rt.resolvesThroughProvider(ctx, value) {
			continue
		}
		out = append(out, reuseCopy{svc: svc, key: key, value: value})
	}
	return out, nil
}

// linkedEnvKey reports whether a Vault reference or a database link sets key on svc.
func linkedEnvKey(svc store.DesiredService, key string) bool {
	_, vault := svc.VaultEnv[key]
	_, database := svc.DatabaseEnv[key]
	return vault || database || (svc.DatabaseAttachment != nil && svc.DatabaseAttachment.EnvVar == key)
}

// addSharedMembers adds shared secrets of the same names, so the rest of a half finished move still shows.
func (rt *Router) addSharedMembers(ctx context.Context, call *secretReuseCall, p *reuseProject, g *secretreuse.Grouper, keys map[string]bool) error {
	for _, t := range p.targets() {
		scope, ref, ok := rt.reuseScope(t)
		if !ok {
			continue
		}
		allowed, err := rt.refAllowed(ctx, call.caller, AbilityReadSensitive, ref)
		if err != nil {
			return err
		}
		if !allowed {
			continue
		}
		shared, err := scope.listKeys(ctx, t.ID)
		if err != nil {
			return fmt.Errorf("list %s secrets: %w", t.Kind, err)
		}
		for _, key := range shared {
			if !keys[key] {
				continue
			}
			value, err := rt.secrets.Resolve(ctx, scope.namespace(t.ID), key)
			if err != nil {
				rt.logger.Warn("api: secret reuse: a shared secret was left out", slog.String("scope", t.Kind), slog.String("id", t.ID), slog.String("key", key), slog.String("error", err.Error()))
				continue
			}
			g.Add(secretreuse.Member{Scope: t.Kind + ":" + t.ID, Key: key}, value)
		}
	}
	return nil
}

// targets are the shared scopes of the project: itself first, then its environments by name.
func (p *reuseProject) targets() []apiclient.SecretReuseTarget {
	if p.id == "" {
		return nil
	}
	out := []apiclient.SecretReuseTarget{{Kind: sharedKindProject, ID: p.id}}
	envs := make([]store.Environment, 0, len(p.envs))
	for _, e := range p.envs {
		// An environment that serves several projects would pass the secret on to apps outside this one.
		if e.ProjectID == p.id && e.Scope != store.EnvironmentScopeGlobal {
			envs = append(envs, e)
		}
	}
	slices.SortFunc(envs, func(a, b store.Environment) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	for _, e := range envs {
		out = append(out, apiclient.SecretReuseTarget{Kind: sharedKindEnvironment, ID: e.ID})
	}
	return out
}

func (rt *Router) reuseScope(t apiclient.SecretReuseTarget) (sharedEnvSecretScope, resourceRef, bool) {
	switch {
	case t.Kind == sharedKindProject && t.ID != "":
		return rt.projectEnvSecretScope(), projectRef(t.ID), true
	case t.Kind == sharedKindEnvironment && t.ID != "" && rt.environments != nil:
		return rt.environmentEnvSecretScope(), environmentRef(t.ID), true
	}
	return sharedEnvSecretScope{}, resourceRef{}, false
}

// members returns the app copies of a group, without the shared ones.
func (p *reuseProject) members(group []secretreuse.Member) []reuseCopy {
	out := make([]reuseCopy, 0, len(group))
	for _, m := range group {
		if c, ok := p.copies[m]; ok {
			out = append(out, c)
		}
	}
	return out
}

// sharedRows are the shared secrets of a group. Replacing the copies does not reach them, so each
// one is named as still holding the old value.
func (p *reuseProject) sharedRows(group []secretreuse.Member) []apiclient.SecretReuseRow {
	var out []apiclient.SecretReuseRow
	for _, m := range group {
		kind, id, ok := strings.Cut(m.Scope, ":")
		if !ok {
			continue
		}
		name := p.name
		if kind == sharedKindEnvironment {
			name = p.envs[id].Name
		}
		out = append(out, apiclient.SecretReuseRow{
			Key: m.Key, Status: secretReuseKept, Reason: reuseReasonSharedCopy,
			Shared: &apiclient.SecretReuseTarget{Kind: kind, ID: id}, SharedName: name,
		})
	}
	return out
}

func (rt *Router) reuseGroupResource(ctx context.Context, call *secretReuseCall, p *reuseProject, group []secretreuse.Member) (apiclient.SecretReuseGroup, error) {
	out := apiclient.SecretReuseGroup{
		ID: secretreuse.ID(group), ProjectID: p.id, Project: p.name,
		Keys: []string{}, Copies: []apiclient.SecretReuseCopy{}, Places: []apiclient.SecretReusePlace{},
	}
	copies := p.members(group)
	apps := map[string]bool{}
	for _, c := range copies {
		apps[c.svc.Name] = true
		if !slices.Contains(out.Keys, c.key) {
			out.Keys = append(out.Keys, c.key)
		}
		out.Copies = append(out.Copies, apiclient.SecretReuseCopy{App: c.svc.Name, Key: c.key, Environment: p.envs[c.svc.EnvironmentID].Name})
	}
	slices.Sort(out.Keys)
	out.AppCount = len(apps)
	for _, key := range out.Keys {
		for _, t := range p.targets() {
			plan, err := rt.planSecretShare(ctx, call, p, copies, t, key)
			if err != nil {
				return out, err
			}
			if plan.offered() {
				out.Places = append(out.Places, plan.place)
			}
		}
	}
	// Best first: usable, then fewer apps that would newly see it, then more copies removed.
	slices.SortStableFunc(out.Places, func(a, b apiclient.SecretReusePlace) int {
		return cmp.Or(boolRank(a.Blocked == "")-boolRank(b.Blocked == ""),
			cmp.Compare(len(a.NewApps), len(b.NewApps)), cmp.Compare(plannedRows(b.Rows), plannedRows(a.Rows)))
	})
	return out, nil
}

func plannedRows(rows []apiclient.SecretReuseRow) int {
	n := 0
	for _, row := range rows {
		if row.Status == secretReusePlanned {
			n++
		}
	}
	return n
}

// handleFindSecretReuse handles POST /api/v1/secrets/reuse: names only, no value, length or digest.
func (rt *Router) handleFindSecretReuse(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[apiclient.SecretReuseFindRequest](w, r, maxDecodeBodyBytes)
	if !ok {
		return
	}
	call, ok := rt.startSecretReuse(w, r, req.StepUp)
	if !ok {
		return
	}
	projects, ok := rt.loadReuseProjects(w, r, call, req.Project)
	if !ok {
		return
	}
	out := apiclient.SecretReuseList{
		Groups:    []apiclient.SecretReuseGroup{},
		MinLength: rt.settingInt(r.Context(), runtimesettings.KeySecretsReuseMinLength, defaultSecretReuseMinLen),
	}
	var found [][]reuseCopy
	for _, p := range projects {
		for _, group := range p.groups {
			res, err := rt.reuseGroupResource(r.Context(), call, p, group)
			if err != nil {
				rt.internalError(w, "api: secret reuse: plan failed", err)
				return
			}
			out.Groups = append(out.Groups, res)
			found = append(found, p.members(group))
		}
	}
	if !rt.auditSecretReuseFind(w, r, call, found) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// auditSecretReuseFind names what the caller is about to learn. Without the row there is no answer.
func (rt *Router) auditSecretReuseFind(w http.ResponseWriter, r *http.Request, call *secretReuseCall, groups [][]reuseCopy) bool {
	named := make([][]apiclient.SecretReuseCopy, 0, len(groups))
	for _, copies := range groups {
		rows := make([]apiclient.SecretReuseCopy, 0, len(copies))
		for _, c := range copies {
			rows = append(rows, apiclient.SecretReuseCopy{App: c.svc.Name, Key: c.key})
		}
		named = append(named, rows)
	}
	entry := rt.secretReuseAudit(r, call, auditActionSecretReuseFind, r.URL.Path, map[string]any{"groups": named})
	entry.Ability = AbilityReadSensitive
	if err := rt.saveAuditEntryErr(r.Context(), entry); err != nil {
		rt.internalError(w, "api: secret reuse: audit failed", err)
		return false
	}
	return true
}

func (rt *Router) secretReuseAudit(r *http.Request, call *secretReuseCall, action, path string, detail map[string]any) store.AuditEntry {
	body, _ := json.Marshal(detail)
	return store.AuditEntry{
		ActorType: call.actor.kind, ActorID: call.actor.id, ActorName: call.actor.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.UserAgent()), Action: action, Detail: string(body),
	}
}

// findReuseGroup returns the group a fix names. A changed membership changes the id, so an old one is gone.
// Any answer, a refusal included, says something about the values, so the audit row comes first.
func (rt *Router) findReuseGroup(w http.ResponseWriter, r *http.Request, call *secretReuseCall, projects []*reuseProject, id string) (*reuseProject, []secretreuse.Member, bool) {
	for _, p := range projects {
		for _, group := range p.groups {
			if secretreuse.ID(group) == id {
				return p, group, rt.auditSecretReuseFind(w, r, call, [][]reuseCopy{p.members(group)})
			}
		}
	}
	if !rt.auditSecretReuseFind(w, r, call, nil) {
		return nil, nil, false
	}
	writeCodedError(w, http.StatusConflict, secretReuseCodeGone, "these copies changed or are already shared; list the reused secrets again")
	return nil, nil, false
}
