package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

type serviceIdentity interface {
	ServiceInstanceID(ctx context.Context, name string) (string, error)
}

// pipelineRefIdentity names the incarnation behind an app or database name, "" when none exists.
func (rt *Router) pipelineRefIdentity(ctx context.Context, ref resourceRef) (string, error) {
	// ref: 38285cd0e3e5
	if ref.kind == refKindDatabase {
		db, err := rt.databases.GetDesiredDatabase(ctx, ref.id)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("load database %q: %w", ref.id, err)
		}
		return db.InstanceID + "@" + db.CreatedAt, nil
	}
	if _, err := rt.apps.GetDesiredService(ctx, ref.id); errors.Is(err, store.ErrServiceNotFound) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("load app %q: %w", ref.id, err)
	}
	ids, ok := rt.apps.(serviceIdentity)
	if !ok {
		return "", errors.New("app identities are not available")
	}
	return ids.ServiceInstanceID(ctx, ref.id)
}

// stampPipelineGrant records on p who vouches for def's privileged steps and
// what their names resolve to now. Call it only after authorizing the caller.
func (rt *Router) stampPipelineGrant(w http.ResponseWriter, r *http.Request, def *pipeline.Definition, p *store.Pipeline) bool {
	p.GrantType, p.GrantID, p.GrantPins = "", "", ""
	app := p.AppName
	if app == "" {
		app = r.PathValue("name")
	}
	steps := pipeline.PrivilegedSteps(def, app)
	refs := slices.Concat(appRefs(steps.JobApps), appRefs(steps.ReleaseApps), databaseRefs(steps.Databases))
	if len(refs) == 0 {
		return true
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: pipeline grant: resolve caller", err)
		return false
	}
	if !rt.authorizePipelineTargets(w, r, def) {
		return false
	}
	pins := map[string]string{}
	for _, ref := range refs {
		id, err := rt.pipelineRefIdentity(r.Context(), ref)
		if err != nil {
			rt.internalError(w, "api: pipeline grant: resolve target", err)
			return false
		}
		pins[string(ref.kind)+":"+ref.id] = id
	}
	raw, err := json.Marshal(pins)
	if err != nil {
		rt.internalError(w, "api: pipeline grant: encode", err)
		return false
	}
	p.GrantType, p.GrantID, p.GrantPins = principalType, principalID, string(raw)
	return true
}

func (rt *Router) grantAbilities(ctx context.Context, principalType, id string) ([]string, error) {
	gone := errors.New("whoever saved this pipeline no longer exists or is disabled, re-save it")
	if principalType == store.PrincipalTypeUser {
		u, err := rt.auth.GetUserByID(ctx, id)
		if errors.Is(err, store.ErrUserNotFound) || (err == nil && rt.accountDisabled(ctx, id)) {
			return nil, gone
		}
		if err != nil {
			return nil, fmt.Errorf("load pipeline author: %w", err)
		}
		return u.Abilities, nil
	}
	rec, err := rt.tokens.GetAPITokenByID(ctx, id)
	if errors.Is(err, store.ErrAPITokenNotFound) {
		return nil, gone
	}
	if err != nil {
		return nil, fmt.Errorf("load pipeline author token: %w", err)
	}
	if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
		return nil, gone
	}
	ownerGone, err := rt.tokenOwnerGone(ctx, rec)
	if err != nil {
		return nil, err
	}
	if ownerGone {
		return nil, gone
	}
	return rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities), nil
}

// AuthorizeSaved implements pipeline.OpsActions for runs with no caller.
func (rt *Router) AuthorizeSaved(ctx context.Context, p store.Pipeline, steps pipeline.Privileged) error {
	if p.GrantType == "" || p.GrantID == "" {
		return errors.New("this pipeline has no recorded author for its backup, run-job or release steps, re-save it")
	}
	var pins map[string]string
	if err := json.Unmarshal([]byte(p.GrantPins), &pins); err != nil {
		return errors.New("this pipeline's recorded targets are unreadable, re-save it")
	}
	abilities, err := rt.grantAbilities(ctx, p.GrantType, p.GrantID)
	if err != nil {
		return err
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, p.GrantType, p.GrantID)
	if err != nil {
		return fmt.Errorf("list policies: %w", err)
	}
	c := &refCaller{principalType: p.GrantType, principalID: p.GrantID, abilities: abilities, policies: policies}
	check := func(ability string, ref resourceRef) error {
		key := string(ref.kind) + ":" + ref.id
		pinned, known := pins[key]
		now, err := rt.pipelineRefIdentity(ctx, ref)
		if err != nil {
			return err
		}
		if !known || pinned != now {
			return fmt.Errorf("%s %q is not what it was when the pipeline was saved, re-save it", ref.kind, ref.id)
		}
		ok, err := rt.refAllowed(ctx, c, ability, ref)
		if err != nil {
			return fmt.Errorf("check %s %q: %w", ref.kind, ref.id, err)
		}
		if !ok {
			return fmt.Errorf("whoever saved this pipeline no longer has %s on %s %q", ability, ref.kind, ref.id)
		}
		return nil
	}
	if len(steps.ReleaseApps) > 0 {
		if err := rt.releaseAuthorAllowed(ctx, p.GrantType, p.GrantID); err != nil {
			return err
		}
	}
	for _, ref := range appRefs(steps.JobApps) {
		if err := check(AbilityRoot, ref); err != nil {
			return err
		}
	}
	for _, ref := range slices.Concat(appRefs(steps.ReleaseApps), databaseRefs(steps.Databases)) {
		if err := check(AbilityWriteSensitive, ref); err != nil {
			return err
		}
	}
	return nil
}

// releaseAuthorAllowed applies authorizeReleaseSteps to whoever saved the pipeline, as they stand now.
func (rt *Router) releaseAuthorAllowed(ctx context.Context, principalType, id string) error {
	scope, err := rt.principalTeamScope(ctx, principalType, id)
	if err != nil {
		return err
	}
	if !gitHubAppTokenAllowed(context.WithValue(ctx, teamScopeKey{}, scope)) {
		return errors.New(msgReleaseTeamScoped)
	}
	if principalType != store.PrincipalTypeToken {
		return nil
	}
	rec, err := rt.tokens.GetAPITokenByID(ctx, id)
	if err != nil {
		return fmt.Errorf("load pipeline author token: %w", err)
	}
	if err := rt.bindAgent(ctx, rec); err != nil {
		return err
	}
	if isAgentToken(rec) {
		return errors.New(msgReleaseAgent)
	}
	return nil
}

// projectSecretsAllowed holds pipeline secret references to write:sensitive,
// the bar for exporting a project with secrets. A project deny still wins.
func projectSecretsAllowed(abilities []string, policies []store.Policy, projectID string) bool {
	matched, allowed := evaluatePolicies(policies, AbilityWriteSensitive, "project:"+projectID)
	return hasAbility(abilities, AbilityWriteSensitive) && (!matched || allowed)
}

// AuthorizeSecretRefs implements pipeline.OpsActions.
func (rt *Router) AuthorizeSecretRefs(ctx context.Context, p store.Pipeline) error {
	scope, projectID := store.ParsePipelineOwner(p.AppName)
	if scope != store.PipelineScopeProject || p.GrantType == "" || p.GrantID == "" {
		return errors.New("this pipeline has no recorded author for its secrets, re-save it")
	}
	abilities, err := rt.grantAbilities(ctx, p.GrantType, p.GrantID)
	if err != nil {
		return err
	}
	if p.GrantType != store.PrincipalTypeUser {
		restricted, err := rt.agentTokenRestricted(ctx, p.GrantID)
		if err != nil {
			return err
		}
		if restricted {
			return errors.New("an agent token without production reach cannot vouch for project secrets, re-save this pipeline")
		}
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, p.GrantType, p.GrantID)
	if err != nil {
		return fmt.Errorf("list policies: %w", err)
	}
	vis, err := rt.principalVisibility(ctx, p.GrantType, p.GrantID)
	if err != nil {
		return fmt.Errorf("resolve pipeline author visibility: %w", err)
	}
	if vis.Restricted || !projectSecretsAllowed(abilities, policies, projectID) {
		return errors.New("whoever saved this pipeline no longer has write:sensitive on this project, re-save it")
	}
	return nil
}

// agentTokenRestricted is restrictedAgent for a saved token, with no request.
func (rt *Router) agentTokenRestricted(ctx context.Context, tokenID string) (bool, error) {
	rec, err := rt.tokens.GetAPITokenByID(ctx, tokenID)
	if err != nil {
		return false, fmt.Errorf("load pipeline author token: %w", err)
	}
	if err := rt.bindAgent(ctx, rec); err != nil {
		return false, err
	}
	return rec.AgentID != "" && !rec.AgentProduction, nil
}
