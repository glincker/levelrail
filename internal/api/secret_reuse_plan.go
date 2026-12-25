package api

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/integrations"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Status of one copy.
const (
	secretReusePlanned  = "planned"
	secretReuseBlocked  = "blocked"
	secretReuseKept     = "kept"
	secretReuseMoved    = "moved"
	secretReuseReplaced = "replaced"
	secretReuseFailed   = "failed"
)

// Reasons next to the ones the store gives.
const (
	reuseReasonAccess       = "not_allowed"
	reuseReasonAppLocked    = "app_protected"
	reuseReasonCompose      = "compose"
	reuseReasonOptedOut     = "no_shared_env"
	reuseReasonCloser       = "environment_has_key"
	reuseReasonProvided     = "integration"
	reuseReasonOutside      = "outside"
	reuseReasonNotSelected  = "not_selected"
	reuseReasonContract     = "env_rules"
	reuseReasonChanged      = "changed"
	reuseReasonError        = "error"
	reuseReasonNotProven    = "not_proven"
	reuseReasonPolicy       = "secret_policy"
	reuseReasonKeyInUse     = "key_in_use"
	reuseReasonSharedPlain  = "shared_plain"
	reuseReasonSharedOther  = "shared_other_value"
	reuseReasonWider        = "wider_scope_has_key"
	reuseReasonNewProtected = "new_app_protected"
	reuseReasonNothing      = "nothing_to_move"
	reuseReasonSharedCopy   = "shared_copy"
)

// reuseSharePlan is one possible move. moves is aligned with place.Rows.
type reuseSharePlan struct {
	place apiclient.SecretReusePlace
	moves []reuseCopy
	value string
}

func (p *reuseSharePlan) offered() bool {
	// ref: 61da52c12cd6
	inside := 0
	for _, row := range p.place.Rows {
		if row.Reason != reuseReasonOutside {
			inside++
		}
	}
	return inside > 1 || (inside == 1 && p.place.Exists)
}

func (p *reuseSharePlan) block(reason string, apps ...string) {
	if p.place.Blocked == "" {
		p.place.Blocked = reason
		p.place.BlockedBy = append([]string{}, apps...)
	}
}

// planSecretShare decides what sharing key in t would do to every app in reach of it.
func (rt *Router) planSecretShare(ctx context.Context, call *secretReuseCall, p *reuseProject, copies []reuseCopy, t apiclient.SecretReuseTarget, key string) (*reuseSharePlan, error) {
	scope, ref, ok := rt.reuseScope(t)
	if !ok {
		return nil, errUnknownSharedScope
	}
	plan := &reuseSharePlan{place: apiclient.SecretReusePlace{
		Kind: t.Kind, ID: t.ID, Name: p.name, Key: key,
		Rows: []apiclient.SecretReuseRow{}, NewApps: []string{}, BlockedBy: []string{},
	}}
	if t.Kind == sharedKindEnvironment {
		plan.place.Name = p.envs[t.ID].Name
	}
	holds := map[string]bool{}
	for _, c := range copies {
		if c.key != key {
			continue
		}
		plan.value, holds[c.svc.Name] = c.value, true
		reason, err := rt.secretShareBlocked(ctx, call.st, call.caller, c.svc, t, key, c.value)
		if err != nil {
			return nil, err
		}
		row := apiclient.SecretReuseRow{App: c.svc.Name, Key: key, Status: secretReusePlanned, Reason: reason}
		if reason != "" {
			row.Status = secretReuseBlocked
		}
		plan.place.Rows = append(plan.place.Rows, row)
		plan.moves = append(plan.moves, c)
	}

	for _, ability := range []string{AbilityReadSensitive, AbilityWriteSensitive} {
		allowed, err := rt.refAllowed(ctx, call.caller, ability, ref)
		if err != nil {
			return nil, err
		}
		if !allowed {
			// Nothing about the scope's own variables is told to someone who may not read them.
			plan.block(reuseReasonAccess)
			return plan, nil
		}
	}
	vars, err := scope.listAll(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("list %s variables: %w", t.Kind, err)
	}
	if i := slices.IndexFunc(vars, func(v store.SharedEnvVar) bool { return v.Key == key }); i >= 0 {
		if !vars[i].Secret {
			plan.block(reuseReasonSharedPlain)
		} else if same, err := rt.sharedValueIs(ctx, scope, t.ID, key, plan.value); err != nil {
			// One unreadable shared secret closes this place, not the whole comparison.
			rt.logger.Error("api: secret reuse: shared secret not readable", slog.String("scope", t.Kind), slog.String("id", t.ID), slog.String("key", key), slog.String("error", err.Error()))
			plan.block(reuseReasonNotProven)
		} else if !same {
			plan.block(reuseReasonSharedOther)
		} else {
			plan.place.Exists = true
		}
	}
	if !plan.place.Exists && plan.place.Blocked == "" {
		if err := rt.planNewReceivers(ctx, call, p, plan, t, key, holds); err != nil {
			return nil, err
		}
	}
	if plannedRows(plan.place.Rows) == 0 || (!plan.place.Exists && plannedRows(plan.place.Rows) < 2) {
		plan.block(reuseReasonNothing)
	}
	return plan, nil
}

// planNewReceivers looks at every app in reach that is not in the group: one with its own value of
// this name stops the plan, one without it would newly receive the secret and is listed.
func (rt *Router) planNewReceivers(ctx context.Context, call *secretReuseCall, p *reuseProject, plan *reuseSharePlan, t apiclient.SecretReuseTarget, key string, holds map[string]bool) error {
	var inUse, guarded, policy []string
	for i, svc := range slices.Concat(p.apps, p.previews) {
		preview := i >= len(p.apps)
		if !reachedByScope(svc, t, key, plan.value) {
			continue
		}
		if mode, _ := rt.secretPolicyMode(ctx, svc.EnvironmentID); mode == runtimesettings.SecretRefModeEnforce {
			policy = append(policy, svc.Name)
		}
		if holds[svc.Name] {
			continue
		}
		if t.Kind == sharedKindProject {
			closer, err := rt.environmentHasKey(ctx, svc.EnvironmentID, key)
			if err != nil {
				return err
			}
			if closer {
				continue
			}
		}
		own, err := rt.hasOwnEnvKey(ctx, call.st, svc, key, preview)
		if err != nil {
			return err
		}
		if preview {
			readable, err := rt.refAllowed(ctx, call.caller, AbilityRead, appRef(svc.Name))
			if err != nil {
				return err
			}
			if !readable {
				plan.block(reuseReasonAccess)
				return nil
			}
		}
		switch {
		case own && !preview:
			inUse = append(inUse, svc.Name)
		case !own:
			plan.place.NewApps = append(plan.place.NewApps, svc.Name)
			if _, protected, err := rt.protectedEnvironmentOf(ctx, svc.Name); err != nil {
				return err
			} else if protected {
				guarded = append(guarded, svc.Name)
			}
		}
	}
	if len(inUse) > 0 {
		plan.block(reuseReasonKeyInUse, inUse...)
	}
	if len(guarded) > 0 {
		plan.block(reuseReasonNewProtected, guarded...)
	}
	if len(policy) > 0 {
		plan.block(reuseReasonPolicy, policy...)
	}
	if len(plan.place.NewApps) > 0 {
		wider, err := rt.widerScopeHasKey(ctx, p.id, t, key)
		if err != nil {
			return err
		}
		if wider {
			// These apps already get the name from further out, and that value would change.
			plan.block(reuseReasonWider, plan.place.NewApps...)
		}
	}
	return nil
}

// reachedByScope follows the order the container's own env is built in.
func reachedByScope(svc store.DesiredService, t apiclient.SecretReuseTarget, key, value string) bool {
	if t.Kind == sharedKindEnvironment {
		return svc.EnvironmentID == t.ID
	}
	return svc.ProjectID == t.ID && !optedOutOfProjectEnv(svc, key, value)
}

// optedOutOfProjectEnv mirrors the container start: the database label only holds back database settings.
func optedOutOfProjectEnv(svc store.DesiredService, key, value string) bool {
	return svc.Labels[spec.NoSharedEnvLabel] != "" ||
		(svc.Labels[spec.NoSharedDatabaseEnvLabel] != "" && spec.IsDatabaseEnv(key, value))
}

func (rt *Router) environmentHasKey(ctx context.Context, envID, key string) (bool, error) {
	if envID == "" || rt.environments == nil {
		return false, nil
	}
	vars, err := rt.environments.ListEnvironmentEnvVarsDetailed(ctx, envID)
	if err != nil {
		return false, fmt.Errorf("list environment variables: %w", err)
	}
	return slices.ContainsFunc(vars, func(v store.SharedEnvVar) bool { return v.Key == key }), nil
}

func (rt *Router) widerScopeHasKey(ctx context.Context, projectID string, t apiclient.SecretReuseTarget, key string) (bool, error) {
	has := func(vars []store.SharedEnvVar) bool {
		return slices.ContainsFunc(vars, func(v store.SharedEnvVar) bool { return v.Key == key })
	}
	if t.Kind == sharedKindEnvironment {
		vars, err := rt.projects.ListProjectEnvVarsDetailed(ctx, projectID)
		if err != nil {
			return false, fmt.Errorf("list project variables: %w", err)
		}
		if has(vars) {
			return true, nil
		}
	}
	p, err := rt.projects.GetProject(ctx, projectID)
	if err != nil {
		return false, fmt.Errorf("load project: %w", err)
	}
	if p.OrgID == "" {
		return false, nil
	}
	vars, err := rt.organizationEnvSecretScope().listAll(ctx, p.OrgID)
	if err != nil {
		return false, fmt.Errorf("list organization variables: %w", err)
	}
	return has(vars), nil
}

// attachedEnvKey reports whether an integration, email provider or model sets key, below or beside the app's own env.
func (rt *Router) attachedEnvKey(ctx context.Context, app, key string) (bool, error) {
	owned, err := rt.modelOwnedEnv(ctx, app)
	if err != nil {
		return false, err
	}
	if owned[key] {
		return true, nil
	}
	if rt.appIntegrations != nil {
		attached, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, app)
		if err != nil {
			return false, fmt.Errorf("list integrations: %w", err)
		}
		for _, a := range attached {
			known, ok := integrations.Get(a.IntegrationKey)
			if !ok || slices.ContainsFunc(known.EnvVars, func(v integrations.EnvVar) bool { return v.Name == key }) {
				return true, nil
			}
		}
	}
	if db, ok := rt.apps.(appEmailStore); ok && slices.Contains(appSMTPEnvNames, key) {
		if _, err := db.GetAppEmailAttachment(ctx, app); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrAppEmailNotFound) {
			return false, fmt.Errorf("load email attachment: %w", err)
		}
	}
	return false, nil
}

// hasOwnEnvKey reports whether svc gets key from anything closer than a shared scope. A preview takes
// over the names of its app without the values, so there a declared secret counts only when stored.
func (rt *Router) hasOwnEnvKey(ctx context.Context, st secretReuseStore, svc store.DesiredService, key string, preview bool) (bool, error) {
	if _, plain := svc.Env[key]; plain || linkedEnvKey(svc, key) {
		return true, nil
	}
	if slices.Contains(store.SecretEnvNames(svc.SecretEnv), key) {
		if !preview {
			return true, nil
		}
		if _, err := st.GetSecretValue(ctx, svc.Name, key); err == nil {
			return true, nil
		} else if !errors.Is(err, store.ErrSecretValueNotFound) {
			return false, fmt.Errorf("check preview secret: %w", err)
		}
	}
	brokers, err := st.ListAppBrokers(ctx, svc.Name)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(brokers, func(b store.AppBroker) bool { return b.KeyEnv == key || b.BaseURLEnv == key }) {
		return true, nil
	}
	return rt.attachedEnvKey(ctx, svc.Name, key)
}

// secretShareBlocked says why svc keeps its own copy, or "". It runs for the plan and again under the app's lock.
func (rt *Router) secretShareBlocked(ctx context.Context, st secretReuseStore, c *refCaller, svc store.DesiredService, t apiclient.SecretReuseTarget, key, value string) (string, error) {
	if t.Kind == sharedKindProject && optedOutOfProjectEnv(svc, key, value) {
		return reuseReasonOptedOut, nil
	}
	if !reachedByScope(svc, t, key, value) {
		return reuseReasonOutside, nil
	}
	allowed, err := rt.reuseAllowed(ctx, c, AbilityWriteSensitive, svc)
	if err != nil {
		return "", err
	}
	if !allowed {
		return reuseReasonAccess, nil
	}
	locked, err := rt.reuseAppLocked(ctx, svc)
	if err != nil {
		return "", err
	}
	if locked {
		return reuseReasonAppLocked, nil
	}
	if svc.AppID != "" {
		// The compose file declares these names, and the next deploy of it would ask for them again.
		if _, err := rt.composeMembers(ctx, svc.AppID); err == nil {
			return reuseReasonCompose, nil
		} else if !errors.Is(err, store.ErrServiceNotFound) {
			return "", fmt.Errorf("check compose app: %w", err)
		}
	}
	if t.Kind == sharedKindProject {
		if closer, err := rt.environmentHasKey(ctx, svc.EnvironmentID, key); err != nil || closer {
			return reuseReasonCloser, err
		}
	}
	if attached, err := rt.attachedEnvKey(ctx, svc.Name, key); err != nil || attached {
		return reuseReasonProvided, err
	}
	if reason, err := st.SecretShareBlock(ctx, svc.Name, key); err != nil || reason != "" {
		return reason, err
	}
	_, protected, err := rt.protectedEnvironmentOf(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	var applied *store.AppliedConfig
	if events := rt.appEvents(); events != nil {
		if applied, err = events.GetAppliedConfig(ctx, svc.Name); err != nil {
			return "", err
		}
	}
	switch {
	case applied == nil && !protected:
		return "", nil
	case applied == nil || applied.Release != desiredRelease(svc):
		return store.SecretSharePendingOpen, nil
	case protected && applied.EnvHashes[key] != store.HashEnvValue(svc.Name, key, value):
		// Only a value that is live already leaves the list of waiting changes as it is.
		return store.SecretSharePendingOpen, nil
	}
	return "", nil
}

// desiredRelease is the release svc should run. A live snapshot of another one means a rollout is
// open, and its container may have been built from the settings before the move.
func desiredRelease(svc store.DesiredService) string {
	return application.ContainerName(svc.Name, application.NameImage(svc), svc.RestartNonce)
}

// sharedValueIs reports whether the scope really hands out value for key.
func (rt *Router) sharedValueIs(ctx context.Context, scope sharedEnvSecretScope, id, key, value string) (bool, error) {
	keys, err := scope.listKeys(ctx, id)
	if err != nil {
		return false, fmt.Errorf("list shared secrets: %w", err)
	}
	if !slices.Contains(keys, key) {
		return false, nil
	}
	shared, err := rt.secrets.Resolve(ctx, scope.namespace(id), key)
	if err != nil {
		return false, fmt.Errorf("read shared secret: %w", err)
	}
	return hmac.Equal([]byte(shared), []byte(value)), nil
}
