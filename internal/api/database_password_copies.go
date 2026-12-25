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
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/dbrotate"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretreuse"
	"github.com/glincker/levelrail/internal/secretrotation"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Where an app gets a variable from.
const (
	envSourceApp          = "env"
	envSourceSecret       = "secret"
	envSourceProject      = "project"
	envSourceEnvironment  = "environment"
	envSourceOrganization = "organization"
)

// Why a copy cannot become a link.
const (
	copyReasonAddress  = "address"
	copyReasonWeak     = "weak_password"
	copyReasonAccess   = "not_allowed"
	copyReasonLocked   = "app_protected"
	copyReasonCompose  = "compose"
	copyReasonApproval = "approval"
	copyReasonNode     = "other_server"
	copyReasonPending  = "pending_changes"
	copyReasonSecret   = "secret_rules"
)

const (
	passwordCopiesCodeFound      = "password_copies"
	passwordCopiesCodeRestricted = "password_copies_restricted"
	passwordCopiesCodeChanged    = "password_copies_changed"
	passwordCopiesPlanPurpose    = "database-password-copies-v1"

	passwordCopiesCodeProtected = "password_rotation_protected"

	auditActionPasswordCopyFind   = "database.password.copy_find"
	auditActionPasswordCopyLinked = "database.password.copy_link"
	auditActionPasswordCopyKept   = "database.password.copy_keep"
)

var errPasswordCopyChanged = errors.New("a copy changed since it was read")

// envValue is what one app gets for one name. The value never leaves the scan.
type envValue struct {
	source, value string
	// secret values are named only to callers who may read the app's secrets.
	secret, unread bool
	// external values live outside this server, so nothing here can compare them.
	external bool
}

// passwordCopy is one variable that holds the password, or one that could not be read.
type passwordCopy struct {
	svc                store.DesiredService
	key, source, field string
	secret, external   bool
	// released means the copy is in the settings the app is recreated with until its changes are approved.
	released bool
}

func (c passwordCopy) ref() apiclient.DatabasePasswordCopyRef {
	// ref: 3b62987db875
	return apiclient.DatabasePasswordCopyRef{App: c.svc.Name, Key: c.key}
}

// passwordCopyScan compares variables with the current password of one database and with nothing else.
type passwordCopyScan struct {
	rt        *Router
	db        *store.DesiredDatabase
	password  string
	weak      bool
	form      dbrotate.LinkForm
	shared    map[string]map[string]envValue
	copies    []passwordCopy
	unchecked []passwordCopy
}

// startPasswordCopyScan loads the current password and the address a link to name resolves to.
func (rt *Router) startPasswordCopyScan(ctx context.Context, name string) (*passwordCopyScan, error) {
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("load database %q: %w", name, err)
	}
	if _, ok := dbrotate.DriverFor(d.Engine); !ok {
		return nil, dbrotate.ErrUnsupported
	}
	sc := &passwordCopyScan{rt: rt, db: d, shared: map[string]map[string]envValue{}, form: rt.databaseLinkForm(ctx, d)}
	key, _ := database.PasswordSecretKey(d.Engine)
	sc.password, err = rt.secrets.Resolve(ctx, name, key)
	if err != nil && !errors.Is(err, secrets.ErrValueNotFound) {
		return nil, fmt.Errorf("read the current password of %q: %w", name, err)
	}
	sc.weak = !secretreuse.Comparable(sc.password, rt.settingInt(ctx, runtimesettings.KeySecretsReuseMinLength, defaultSecretReuseMinLen))
	return sc, nil
}

// databaseLinkForm mirrors how a container resolves a link to d.
func (rt *Router) databaseLinkForm(ctx context.Context, d *store.DesiredDatabase) dbrotate.LinkForm {
	port, _ := database.ContainerPort(d.Engine)
	f := dbrotate.LinkForm{
		Scheme: database.ClientScheme(d.Engine), User: d.Name, Path: "/" + d.Name, Port: strconv.Itoa(port),
		Hosts: []string{database.ContainerName(d.Name), application.DatabaseHost(d.Name, rt.meshZone)},
	}
	switch {
	case d.Engine == store.EngineDocumentDB:
		f.Query = database.DocumentDBClientQuery
	case d.Engine == store.EngineMongoDB:
		f.Query = "authSource=admin"
		if d.OplogTargetID != "" {
			f.Query += "&directConnection=true"
		}
	case database.SupportsTLS(d.Engine) && rt.databaseTLSEnabled(ctx, *d) && !rt.databaseTLSOptional(ctx, d.Name):
		f.Query = "sslmode=require"
	}
	if database.PoolerActive(d) {
		f.PoolerPort = strconv.Itoa(database.PoolerPort)
		if database.SupportsField(d.Engine, "direct_url") {
			f.DirectField = "direct_url"
		}
	}
	return f
}

func (rt *Router) databaseTLSOptional(ctx context.Context, name string) bool {
	g, ok := rt.databases.(interface {
		GetDatabaseTLSMode(ctx context.Context, database string) (string, error)
	})
	if !ok {
		return false
	}
	mode, err := g.GetDatabaseTLSMode(ctx, name)
	return err == nil && mode == store.DatabaseTLSModeOptional
}

// scanPasswordCopies looks through every app for the current password of name.
func (rt *Router) scanPasswordCopies(ctx context.Context, name string) (*passwordCopyScan, error) {
	sc, err := rt.startPasswordCopyScan(ctx, name)
	if err != nil || sc.password == "" {
		return sc, err
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	for _, svc := range apps {
		copies, unchecked, err := sc.app(ctx, svc)
		if err != nil {
			return nil, fmt.Errorf("check app %q: %w", svc.Name, err)
		}
		sc.copies, sc.unchecked = append(sc.copies, copies...), append(sc.unchecked, unchecked...)
	}
	byName := func(a, b passwordCopy) int {
		return cmp.Or(strings.Compare(a.svc.Name, b.svc.Name), strings.Compare(a.key, b.key))
	}
	slices.SortFunc(sc.copies, byName)
	slices.SortFunc(sc.unchecked, byName)
	return sc, nil
}

func (sc *passwordCopyScan) app(ctx context.Context, svc store.DesiredService) (copies, unchecked []passwordCopy, err error) {
	env, err := sc.effectiveEnv(ctx, svc)
	if err != nil {
		return nil, nil, err
	}
	copies, unchecked = sc.match(svc, env)
	rec, err := sc.rt.releasedCopy(ctx, svc)
	if err != nil {
		return nil, nil, fmt.Errorf("read released settings: %w", err)
	}
	if rec == nil {
		return copies, unchecked, nil
	}
	released, err := sc.rt.openReleased(ctx, rec)
	if err != nil {
		sc.rt.logger.Warn("api: password copies: released settings unreadable", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return copies, append(unchecked, passwordCopy{svc: svc, source: envSourceApp, released: true}), nil
	}
	if env, err = sc.releasedEnv(ctx, svc, released); err != nil {
		return nil, nil, err
	}
	moreCopies, moreUnchecked := sc.match(svc, env)
	return mergeReleased(copies, moreCopies), mergeReleased(unchecked, moreUnchecked), nil
}

// mergeReleased adds what only the released settings hold. A name in both is one entry.
func mergeReleased(saved, released []passwordCopy) []passwordCopy {
	for _, c := range released {
		c.released, c.field = true, ""
		if i := slices.IndexFunc(saved, func(o passwordCopy) bool { return o.key == c.key }); i >= 0 {
			saved[i].released, saved[i].external = true, saved[i].external && c.external
			continue
		}
		saved = append(saved, c)
	}
	return saved
}

func (sc *passwordCopyScan) match(svc store.DesiredService, env map[string]envValue) (copies, unchecked []passwordCopy) {
	for key, v := range env {
		c := passwordCopy{svc: svc, key: key, source: v.source, secret: v.secret, external: v.external}
		switch {
		case v.unread:
			unchecked = append(unchecked, c)
		case sc.form.HoldsPassword(v.value, sc.password, sc.weak):
			c.field = sc.form.Field(v.value, sc.password)
			copies = append(copies, c)
		}
	}
	return copies, unchecked
}

// effectiveEnv follows the order a container's env is built in, so a name something closer overrides does not count.
func (sc *passwordCopyScan) effectiveEnv(ctx context.Context, svc store.DesiredService) (map[string]envValue, error) {
	rt, env := sc.rt, map[string]envValue{}
	add := func(layer map[string]envValue, project bool) {
		for k, v := range layer {
			if !project || !optedOutOfProjectEnv(svc, k, v.value) {
				env[k] = v
			}
		}
	}
	if svc.ProjectID != "" && rt.projects != nil && svc.Labels[spec.NoSharedEnvLabel] == "" {
		p, err := rt.projects.GetProject(ctx, svc.ProjectID)
		if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			return nil, fmt.Errorf("load project: %w", err)
		}
		if err == nil {
			if p.OrgID != "" && rt.organizations != nil {
				layer, err := sc.sharedLayer(ctx, envSourceOrganization, rt.organizationEnvSecretScope(), p.OrgID)
				if err != nil {
					return nil, err
				}
				add(layer, true)
			}
			layer, err := sc.sharedLayer(ctx, envSourceProject, rt.projectEnvSecretScope(), svc.ProjectID)
			if err != nil {
				return nil, err
			}
			add(layer, true)
		}
	}
	if svc.EnvironmentID != "" && rt.environments != nil {
		layer, err := sc.sharedLayer(ctx, envSourceEnvironment, rt.environmentEnvSecretScope(), svc.EnvironmentID)
		if err != nil {
			return nil, err
		}
		add(layer, false)
	}
	return env, sc.addOwnEnv(ctx, svc, env, func(key string) (envValue, bool) { return sc.read(ctx, svc.Name, key) })
}

// releasedEnv is effectiveEnv for a container recreated from the last approved release.
func (sc *passwordCopyScan) releasedEnv(ctx context.Context, svc store.DesiredService, s store.ReleasedSettings) (map[string]envValue, error) {
	env, was := map[string]envValue{}, s.Overlay(svc)
	for _, tier := range []string{store.ReleasedTierOrganization, store.ReleasedTierProject, store.ReleasedTierEnvironment, store.ReleasedTierIntegrations} {
		source := tier
		if tier == store.ReleasedTierIntegrations {
			source = envSourceApp
		}
		project := tier == store.ReleasedTierOrganization || tier == store.ReleasedTierProject
		for k, value := range s.Tiers[tier] {
			if project && optedOutOfProjectEnv(was, k, value) {
				continue
			}
			provider := sc.rt.resolvesThroughProvider(ctx, value)
			env[k] = envValue{source: source, value: value, secret: slices.Contains(s.TierSecrets, k), unread: provider, external: provider}
		}
	}
	return env, sc.addOwnEnv(ctx, was, env, func(key string) (envValue, bool) {
		if value, ok := s.Secrets[key]; ok {
			provider := sc.rt.resolvesThroughProvider(ctx, value)
			return envValue{value: value, secret: true, unread: provider, external: provider}, true
		}
		if slices.Contains(s.Unset, key) {
			return envValue{}, false
		}
		return sc.read(ctx, svc.Name, key)
	})
}

// addOwnEnv puts svc's own variables over the shared ones in env and drops the names a link or a model provides.
func (sc *passwordCopyScan) addOwnEnv(ctx context.Context, svc store.DesiredService, env map[string]envValue, secret func(key string) (envValue, bool)) error {
	for k, v := range svc.Env {
		provider := sc.rt.resolvesThroughProvider(ctx, v)
		env[k] = envValue{source: envSourceApp, value: v, unread: provider, external: provider}
	}
	reserved := secrets.AppNamespace(svc.Name) != nil
	for _, key := range store.SecretEnvNames(svc.SecretEnv) {
		// A reserved name is never read: it is the namespace of something else, and such an app does not start.
		v := envValue{secret: true, unread: true, external: true}
		if !reserved {
			var exists bool
			if v, exists = secret(key); !exists {
				continue
			}
		}
		v.source = envSourceSecret
		env[key] = v
	}
	for key := range svc.VaultEnv {
		env[key] = envValue{source: envSourceSecret, secret: true, unread: true, external: true}
	}
	owned, err := sc.rt.modelOwnedEnv(ctx, svc.Name)
	if err != nil {
		return err
	}
	for key := range owned {
		delete(env, key)
	}
	for key := range databaseEnvRefs(&svc) {
		delete(env, key)
	}
	for key := range env {
		// The kept old value of a rotated secret is no login the app uses.
		if secretrotation.IsPreviousKey(key) {
			delete(env, key)
		}
	}
	return nil
}

// read returns one stored secret. The error is dropped on purpose: it could quote the value.
func (sc *passwordCopyScan) read(ctx context.Context, namespace, key string) (v envValue, exists bool) {
	if err := secrets.AppNamespace(namespace); err != nil {
		return envValue{secret: true, unread: true}, true
	}
	value, err := sc.rt.secrets.Resolve(ctx, namespace, key)
	if errors.Is(err, secrets.ErrValueNotFound) {
		return envValue{}, false
	}
	provider := err == nil && sc.rt.resolvesThroughProvider(ctx, value)
	return envValue{value: value, secret: true, unread: err != nil || provider, external: provider}, true
}

// sharedLayer reads each shared scope once per scan.
func (sc *passwordCopyScan) sharedLayer(ctx context.Context, source string, scope sharedEnvSecretScope, id string) (map[string]envValue, error) {
	cacheKey := source + ":" + id
	if layer, ok := sc.shared[cacheKey]; ok {
		return layer, nil
	}
	vars, err := scope.listAll(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list %s variables: %w", source, err)
	}
	layer := make(map[string]envValue, len(vars))
	for _, sv := range vars {
		provider := sc.rt.resolvesThroughProvider(ctx, sv.Value)
		v := envValue{value: sv.Value, unread: provider, external: provider}
		if sv.Secret {
			var exists bool
			if v, exists = sc.read(ctx, scope.namespace(id), sv.Key); !exists {
				continue
			}
		}
		v.source = source
		layer[sv.Key] = v
	}
	sc.shared[cacheKey] = layer
	return layer, nil
}

// passwordCopyVisible reports whether c may be named to the caller.
func (rt *Router) passwordCopyVisible(ctx context.Context, caller *refCaller, c passwordCopy) (bool, error) {
	ability := AbilityRead
	if c.secret {
		ability = AbilityReadSensitive
	}
	return rt.reuseAllowed(ctx, caller, ability, c.svc)
}

// passwordCopyBlocked says why c cannot become a link for this caller, or "".
func (rt *Router) passwordCopyBlocked(ctx context.Context, caller *refCaller, sc *passwordCopyScan, c passwordCopy) (string, error) {
	ability := AbilityWrite
	if c.secret {
		ability = AbilityWriteSensitive
	}
	if allowed, err := rt.reuseAllowed(ctx, caller, ability, c.svc); err != nil || !allowed {
		return copyReasonAccess, err
	}
	switch {
	case c.released:
		return copyReasonApproval, nil
	case sc.weak:
		return copyReasonWeak, nil
	case c.field == "":
		return copyReasonAddress, nil
	case c.field != "password" && c.svc.NodeID != sc.db.NodeID && rt.meshZone == "":
		return copyReasonNode, nil
	}
	if locked, err := rt.reuseAppLocked(ctx, c.svc); err != nil || locked {
		return copyReasonLocked, err
	}
	if c.svc.AppID != "" {
		// The next deploy of the compose file writes the variable again.
		if _, err := rt.composeMembers(ctx, c.svc.AppID); err == nil {
			return copyReasonCompose, nil
		} else if !errors.Is(err, store.ErrServiceNotFound) {
			return "", fmt.Errorf("check compose app: %w", err)
		}
	}
	if _, protected, err := rt.protectedEnvironmentOf(ctx, c.svc.Name); err != nil || protected {
		return copyReasonApproval, err
	}
	// The restart after the rotation would make every other saved change live too.
	pending, err := rt.computePendingChanges(ctx, c.svc)
	if err != nil || pending.Pending {
		return copyReasonPending, err
	}
	if c.source == envSourceSecret {
		st, ok := rt.apps.(interface {
			SecretShareBlock(ctx context.Context, app, key string) (string, error)
		})
		if !ok {
			return copyReasonSecret, nil
		}
		if reason, err := st.SecretShareBlock(ctx, c.svc.Name, c.key); err != nil || reason != "" {
			return copyReasonSecret, err
		}
	}
	return "", nil
}

// planPasswordCopies turns a scan into what this caller may know. Restricted carries no detail: neither how
// many copies are hidden nor where.
func (rt *Router) planPasswordCopies(ctx context.Context, caller *refCaller, sc *passwordCopyScan) (apiclient.DatabasePasswordCopies, error) {
	out := apiclient.DatabasePasswordCopies{
		Database: sc.db.Name, Copies: []apiclient.DatabasePasswordCopy{}, Unchecked: []apiclient.DatabasePasswordCopyRef{},
	}
	for _, c := range sc.copies {
		visible, err := rt.passwordCopyVisible(ctx, caller, c)
		if err != nil {
			return out, err
		}
		if !visible {
			out.Restricted = true
			continue
		}
		if rt.passwordCopyKeyHidden(ctx, c) {
			row := apiclient.DatabasePasswordCopy{App: c.svc.Name, Source: c.source, Reason: copyReasonSecret}
			if !slices.Contains(out.Copies, row) {
				out.Copies = append(out.Copies, row)
			}
			continue
		}
		reason, err := rt.passwordCopyBlocked(ctx, caller, sc, c)
		if err != nil {
			return out, fmt.Errorf("check app %q: %w", c.svc.Name, err)
		}
		row := apiclient.DatabasePasswordCopy{App: c.svc.Name, Key: c.key, Source: c.source, Field: c.field, Reason: reason}
		if reason != "" {
			row.Field = ""
		}
		out.Copies = append(out.Copies, row)
	}
	for _, c := range sc.unchecked {
		visible, err := rt.passwordCopyVisible(ctx, caller, c)
		if err != nil {
			return out, err
		}
		ref := c.ref()
		if rt.passwordCopyKeyHidden(ctx, c) {
			ref.Key = ""
		}
		if visible && !slices.Contains(out.Unchecked, ref) {
			out.Unchecked = append(out.Unchecked, ref)
		}
	}
	// Bound to names and to when the password last changed. The password itself stays out, even keyed.
	out.PlanHash = rt.secretReuseHash(passwordCopiesPlanPurpose, rt.databasePasswordChangedAt(ctx, sc.db), out)
	return out, nil
}

// passwordCopyKeyHidden reports whether c is a secret of an app that never shows its secrets. Saying which one
// holds the password would reveal its value to anyone who knows the password.
func (rt *Router) passwordCopyKeyHidden(ctx context.Context, c passwordCopy) bool {
	if !c.secret || c.source != envSourceSecret {
		return false
	}
	for _, name := range reuseAppNames(c.svc) {
		if settings, ok := rt.envSettingsFor(ctx, name); !ok || settings.SecretsWriteOnly {
			return true
		}
	}
	return false
}

func (rt *Router) databasePasswordChangedAt(ctx context.Context, d *store.DesiredDatabase) string {
	key, _ := database.PasswordSecretKey(d.Engine)
	keys, err := rt.secrets.ListKeys(ctx, d.Name)
	if err != nil {
		return ""
	}
	for _, k := range keys {
		if k.Key == key {
			return store.FormatAuditTime(k.UpdatedAt)
		}
	}
	return ""
}

// refuseAgentForPasswordCopies keeps agents out: an answer tells which apps hold a credential.
func (rt *Router) refuseAgentForPasswordCopies(w http.ResponseWriter, r *http.Request) bool {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: password copies: resolve caller", err)
		return true
	}
	if rt.callerIsAgent(r) || isAgentToken(rec) || agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, "rotating a database password is not available to agent tokens")
		return true
	}
	return false
}

func (rt *Router) loadPasswordCopies(w http.ResponseWriter, r *http.Request, name string) (*passwordCopyScan, apiclient.DatabasePasswordCopies, bool) {
	var plan apiclient.DatabasePasswordCopies
	sc, err := rt.scanPasswordCopies(r.Context(), name)
	if err == nil {
		var caller *refCaller
		if caller, err = rt.newRefCaller(r); err == nil {
			plan, err = rt.planPasswordCopies(r.Context(), caller, sc)
		}
	}
	if err != nil {
		rt.writeDBRotationError(w, "api: password copies: search failed", name, err)
		return nil, plan, false
	}
	return sc, plan, true
}

// handleFindDatabasePasswordCopies lists the apps that hold the owner password itself. It answers names only
// and changes nothing.
func (rt *Router) handleFindDatabasePasswordCopies(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if rt.rotationOrOff(w) == nil || rt.refuseAgentForPasswordCopies(w, r) {
		return
	}
	var req struct {
		StepUp *stepUpProof `json:"step_up,omitempty"`
	}
	if err := decodeJSONBodyLimit(r, &req, stepUpBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	name := r.PathValue("name")
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, dbPasswordRotationStepUpApp+":"+name, "check who holds a copy of a database password", "this check"); !ok {
		return
	}
	_, plan, ok := rt.loadPasswordCopies(w, r, name)
	if !ok {
		return
	}
	held, hidden, err := rt.heldAppNames(r, name)
	if err != nil {
		rt.writeDBRotationError(w, "api: password copies: check apps failed", name, err)
		return
	}
	plan.HeldApps, plan.Restricted = held, plan.Restricted || hidden
	if rt.auditPasswordCopyFind(w, r, plan) {
		writeJSON(w, http.StatusOK, plan)
	}
}

// auditPasswordCopyFind names what the caller is about to learn. Without the row there is no answer.
func (rt *Router) auditPasswordCopyFind(w http.ResponseWriter, r *http.Request, plan apiclient.DatabasePasswordCopies) bool {
	refs := make([]apiclient.DatabasePasswordCopyRef, 0, len(plan.Copies))
	for _, c := range plan.Copies {
		refs = append(refs, apiclient.DatabasePasswordCopyRef{App: c.App, Key: c.Key})
	}
	body, err := json.Marshal(map[string]any{"copies": refs, "unchecked": plan.Unchecked, "restricted": plan.Restricted})
	if err == nil {
		a := rt.accessActor(r)
		err = rt.saveAuditEntryErr(r.Context(), store.AuditEntry{
			ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityWriteSensitive, Method: r.Method,
			Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.UserAgent()),
			Action: auditActionPasswordCopyFind, Detail: string(body),
		})
	}
	if err != nil {
		rt.internalError(w, "api: password copies: audit failed", err)
		return false
	}
	return true
}

// heldDependents lists the running apps a rotation of name would restart although nothing may restart them
// unattended: protected ones, and ones whose saved changes wait for an approval.
func (rt *Router) heldDependents(ctx context.Context, name string) ([]store.DesiredService, error) {
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var held []store.DesiredService
	for _, svc := range apps {
		if svc.Suspended {
			continue
		}
		uses, err := rt.runsOnDatabase(ctx, svc, name)
		if err != nil {
			return nil, err
		}
		if !uses {
			continue
		}
		locked, err := rt.reuseAppLocked(ctx, svc)
		if err != nil {
			return nil, err
		}
		if !locked {
			reason, err := rt.protectedRestartReason(ctx, svc)
			if err != nil {
				return nil, fmt.Errorf("check approval of %q: %w", svc.Name, err)
			}
			locked = reason != ""
		}
		if locked {
			held = append(held, svc)
		}
	}
	return held, nil
}

// runsOnDatabase is usesDatabase that also sees a link only the released settings still have.
func (rt *Router) runsOnDatabase(ctx context.Context, svc store.DesiredService, name string) (bool, error) {
	if usesDatabase(&svc, name) {
		return true, nil
	}
	rec, err := rt.releasedCopy(ctx, svc)
	if err != nil || rec == nil {
		return false, err
	}
	s, err := rt.openReleased(ctx, rec)
	if err != nil {
		// The search for copies reports this app as not checked.
		return false, nil
	}
	was := s.Overlay(svc)
	return usesDatabase(&was, name), nil
}

// heldAppNames names the held apps r may see. hidden means there are others.
func (rt *Router) heldAppNames(r *http.Request, name string) (names []string, hidden bool, err error) {
	names = []string{}
	held, err := rt.heldDependents(r.Context(), name)
	if err != nil || len(held) == 0 {
		return names, false, err
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		return names, false, err
	}
	for _, svc := range held {
		visible, err := rt.reuseAllowed(r.Context(), caller, AbilityRead, svc)
		if err != nil {
			return names, false, err
		}
		if visible {
			names = append(names, svc.Name)
		} else {
			hidden = true
		}
	}
	return names, hidden, nil
}

// refuseHeldDependents answers before anything changes when an app must not be restarted.
func (rt *Router) refuseHeldDependents(w http.ResponseWriter, r *http.Request, name string) bool {
	names, hidden, err := rt.heldAppNames(r, name)
	switch {
	case err != nil:
		rt.writeDBRotationError(w, "api: password rotation: check apps failed", name, err)
	case hidden:
		return refuseRestrictedCopies(w, apiclient.DatabasePasswordCopies{Restricted: true})
	case len(names) > 0:
		writeCodedError(w, http.StatusConflict, passwordCopiesCodeProtected,
			"a rotation restarts apps that are protected or have changes waiting for approval: "+strings.Join(names, ", ")+"; unprotect them or deploy their changes first")
	default:
		return false
	}
	return true
}

// settlePasswordCopies links or knowingly leaves every copy before a rotation, and returns the ones left. false means it answered.
// Links come first and resolve to the password still in force, so stopping anywhere breaks no app.
func (rt *Router) settlePasswordCopies(w http.ResponseWriter, r *http.Request, name string, choice *apiclient.DatabasePasswordCopyChoice) ([]apiclient.DatabasePasswordCopy, bool) {
	sc, plan, ok := rt.loadPasswordCopies(w, r, name)
	if !ok || refuseRestrictedCopies(w, plan) {
		return nil, false
	}
	if len(plan.Copies) == 0 {
		return nil, true
	}
	if choice == nil {
		writeCodedError(w, http.StatusConflict, passwordCopiesCodeFound, "apps hold a copy of this password and would lose the database: list the copies, then link or leave each one")
		return nil, false
	}
	if choice.PlanHash != plan.PlanHash {
		refuseChangedCopies(w)
		return nil, false
	}
	if msg := checkCopyChoice(plan.Copies, choice); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return nil, false
	}
	byApp := map[string][]string{}
	for _, ref := range choice.Link {
		byApp[ref.App] = append(byApp[ref.App], ref.Key)
	}
	for _, app := range slices.Sorted(maps.Keys(byApp)) {
		err := rt.linkPasswordCopies(r, sc, app, byApp[app])
		if errors.Is(err, errPasswordCopyChanged) {
			refuseChangedCopies(w)
			return nil, false
		}
		if err != nil {
			rt.internalError(w, "api: password copies: link failed", err, slog.String("name", app))
			return nil, false
		}
	}
	// Read again: only what the person chose to leave may still hold the password.
	_, left, ok := rt.loadPasswordCopies(w, r, name)
	if !ok || refuseRestrictedCopies(w, left) {
		return nil, false
	}
	for _, c := range left.Copies {
		if !slices.Contains(choice.Keep, apiclient.DatabasePasswordCopyRef{App: c.App, Key: c.Key}) {
			refuseChangedCopies(w)
			return nil, false
		}
	}
	return left.Copies, true
}

func (rt *Router) auditKeptPasswordCopies(r *http.Request, name string, kept []apiclient.DatabasePasswordCopy) {
	for _, c := range kept {
		rt.auditNamedDetail(r, auditActionPasswordCopyKept, "/api/v1/apps/"+c.App+"/connections", http.StatusOK,
			cmp.Or(c.Key, "a write only secret")+" keeps the old password of database "+name)
	}
}

func refuseRestrictedCopies(w http.ResponseWriter, plan apiclient.DatabasePasswordCopies) bool {
	if plan.Restricted {
		writeCodedError(w, http.StatusConflict, passwordCopiesCodeRestricted, "this password cannot be rotated from your account; ask an administrator to rotate it")
	}
	return plan.Restricted
}

func refuseChangedCopies(w http.ResponseWriter) {
	writeCodedError(w, http.StatusConflict, passwordCopiesCodeChanged, "the copies changed since they were shown, so the password was not rotated; links already made keep working, review the list again")
}

// checkCopyChoice makes sure every copy shown has exactly one answer, and only linkable ones are linked.
func checkCopyChoice(copies []apiclient.DatabasePasswordCopy, choice *apiclient.DatabasePasswordCopyChoice) string {
	if len(choice.Link)+len(choice.Keep) != len(copies) {
		return "say for every copy whether it is linked or left"
	}
	for _, c := range copies {
		ref := apiclient.DatabasePasswordCopyRef{App: c.App, Key: c.Key}
		link, keep := slices.Contains(choice.Link, ref), slices.Contains(choice.Keep, ref)
		switch {
		case link == keep:
			return "say for every copy whether it is linked or left"
		case link && c.Reason != "":
			return c.App + " (" + c.Key + ") cannot be linked, it can only be left"
		}
	}
	return ""
}

// linkPasswordCopies replaces the named copies of one app under its lock, after every check ran again.
func (rt *Router) linkPasswordCopies(r *http.Request, seen *passwordCopyScan, app string, keys []string) error {
	ctx := r.Context()
	defer lockAppName(app)()
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return errPasswordCopyChanged
	}
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	sc, err := rt.startPasswordCopyScan(ctx, seen.db.Name)
	if err != nil {
		return err
	}
	copies, _, err := sc.app(ctx, *svc)
	if err != nil {
		return err
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		return err
	}
	// All checks of the app come before its first write: that write is itself a saved change.
	todo := make([]passwordCopy, 0, len(keys))
	for _, key := range keys {
		same := func(c passwordCopy) bool { return c.key == key }
		now, before := slices.IndexFunc(copies, same), slices.IndexFunc(seen.copies, func(c passwordCopy) bool { return c.key == key && c.svc.Name == app })
		if now < 0 || before < 0 || copies[now].field != seen.copies[before].field || copies[now].source != seen.copies[before].source {
			return errPasswordCopyChanged
		}
		reason, err := rt.passwordCopyBlocked(ctx, caller, sc, copies[now])
		if err != nil {
			return err
		}
		if reason != "" {
			return errPasswordCopyChanged
		}
		todo = append(todo, copies[now])
	}
	for _, c := range todo {
		if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, c.key, &store.DatabaseEnvRef{Database: sc.db.Name, Field: c.field}); err != nil {
			return fmt.Errorf("link %s: %w", c.key, err)
		}
	}
	rt.auditNamedDetail(r, auditActionPasswordCopyLinked, "/api/v1/apps/"+app+"/connections", http.StatusOK, strings.Join(keys, ", ")+" now linked to database "+sc.db.Name)
	rt.recordAppEvent(r, store.AppEvent{
		AppName: app, Kind: store.AppEventEnvChange, Keys: keys,
		Title: "Linked to a database", Detail: strings.Join(keys, ", ") + " now comes from " + sc.db.Name + " instead of a saved copy",
	})
	return nil
}

// dbRotationGate answers the schedule, which has no caller: only why it must wait.
type dbRotationGate struct{ rt *Router }

func (g dbRotationGate) Hold(ctx context.Context, name string) (string, error) {
	if g.rt.emergencyLockedNow(ctx) {
		return dbrotate.ReasonEmergency, nil
	}
	held, err := g.rt.heldDependents(ctx, name)
	if err != nil {
		return "", err
	}
	if len(held) > 0 {
		return dbrotate.ReasonProtected, nil
	}
	sc, err := g.rt.scanPasswordCopies(ctx, name)
	if err != nil {
		return "", err
	}
	if len(sc.copies) > 0 {
		return dbrotate.ReasonCopies, nil
	}
	for _, c := range sc.unchecked {
		if !c.external {
			return "", fmt.Errorf("a variable of app %q could not be read", c.svc.Name)
		}
	}
	return "", nil
}

// restartingApps lists the apps whose newest release is not live yet, read from their own release record.
func (rt *Router) restartingApps(ctx context.Context, names []string) []string {
	out := []string{}
	events := rt.appEvents()
	if events == nil {
		return out
	}
	for _, name := range names {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		if err != nil || svc.Suspended {
			continue
		}
		if applied, err := events.GetAppliedConfig(ctx, name); err == nil && applied != nil && applied.Release != desiredRelease(*svc) {
			out = append(out, name)
		}
	}
	return out
}
