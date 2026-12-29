package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

var errHeldStateUnreadable = errors.New("cannot read the current secrets or variables, so an approval cannot be tied to its state: fix the secrets or ask a person to do this")

const heldStateKeyPurpose = "agent-hold-state"

type heldProcessReader interface {
	GetServiceProcesses(ctx context.Context, service string) (map[string]spec.Process, error)
}

const (
	heldSubjectsKey         = "@subjects"
	promoteAppPattern       = "POST /api/v1/apps/{name}/promote"
	createAppPattern        = "POST /api/v1/apps"
	createDatabasePattern   = "POST /api/v1/databases"
	installTemplatePattern  = "POST /api/v1/service-templates/{id}/install"
	deployTemplatePattern   = "POST /api/v1/service-templates/{id}/deploy"
	candidatePromotePattern = "POST /api/v1/apps/{name}/candidate/promote"
	functionRollbackPattern = "POST /api/v1/functions/{name}/rollback"
	staticPromotePattern    = "POST /api/v1/static-sites/{name}/deploys/{deployId}/promote"
	deleteEnvPattern        = "DELETE /api/v1/environments/{id}"
	deleteOrgPattern        = "DELETE /api/v1/organizations/{id}"
	heldPromoteTargetPrefix = "target "
)

// heldSubjects names what a hold's state covers. It is kept in the state so approval and release recompute the same.
type heldSubjects struct {
	App       string `json:"app,omitempty"`
	Database  string `json:"database,omitempty"`
	Project   string `json:"project,omitempty"`
	PromoteTo string `json:"promote_to,omitempty"`
	Target    string `json:"target,omitempty"`
	// Candidate adds the version on trial; StaticSite adds the published site of App and the deploy to publish.
	Candidate    bool   `json:"candidate,omitempty"`
	StaticSite   bool   `json:"static_site,omitempty"`
	StaticDeploy string `json:"static_deploy,omitempty"`
	Environment  string `json:"environment,omitempty"`
	Organization string `json:"organization,omitempty"`
	Template     string `json:"template,omitempty"`
}

// heldSubjectsOf reads the subjects from the route, or from the body for a create or a promote.
func heldSubjectsOf(req agentRequest, body []byte) heldSubjects {
	var in struct {
		Name   string `json:"name"`
		To     string `json:"to"`
		Target string `json:"target"`
	}
	if len(body) > 0 {
		// Decoded as the handlers do; a body they would refuse names nothing.
		_ = json.NewDecoder(bytes.NewReader(body)).Decode(&in)
	}
	switch {
	case req.ResourceKind == "app":
		s := heldSubjects{App: req.ResourceName}
		if req.Pattern == promoteAppPattern {
			s.PromoteTo, s.Target = in.To, in.Target
		}
		s.Candidate = req.Pattern == candidatePromotePattern
		return s
	case req.Pattern == functionRollbackPattern:
		return heldSubjects{App: pathSegmentAfter(req.Path, "functions")}
	case req.Pattern == staticPromotePattern:
		return heldSubjects{App: pathSegmentAfter(req.Path, "static-sites"), StaticSite: true, StaticDeploy: pathSegmentAfter(req.Path, "deploys")}
	case req.Pattern == deployTemplatePattern:
		return heldSubjects{Template: pathSegmentAfter(req.Path, "service-templates")}
	case req.Pattern == deleteEnvPattern:
		return heldSubjects{Environment: pathSegmentAfter(req.Path, "environments")}
	case req.Pattern == deleteOrgPattern:
		return heldSubjects{Organization: pathSegmentAfter(req.Path, "organizations")}
	case req.ResourceKind == "database":
		return heldSubjects{Database: req.ResourceName}
	case req.ProjectPathID != "":
		return heldSubjects{Project: req.ProjectPathID}
	case req.Pattern == createAppPattern || req.Pattern == installTemplatePattern:
		return heldSubjects{App: in.Name}
	case req.Pattern == createDatabasePattern:
		return heldSubjects{Database: in.Name}
	}
	return heldSubjects{}
}

// pathSegmentAfter is the path segment that follows name, "" when there is none.
func pathSegmentAfter(path, name string) string {
	segments := strings.Split(path, "/")
	if i := slices.Index(segments, name); i >= 0 && i+1 < len(segments) {
		return segments[i+1]
	}
	return ""
}

// agentHoldState is the per part digest of everything a held request acts on, "" when nothing can be named.
func (rt *Router) agentHoldState(ctx context.Context, req agentRequest) (string, error) {
	return rt.heldStateOf(ctx, req, heldSubjectsOf(req, nil))
}

// heldStateOf digests the subjects s of request req.
func (rt *Router) heldStateOf(ctx context.Context, req agentRequest, s heldSubjects) (string, error) {
	// ref: 312bb7058e36
	if s == (heldSubjects{}) {
		return "", nil
	}
	parts := map[string]any{}
	if s.App != "" {
		if err := rt.addAppState(ctx, parts, "", s.App); err != nil {
			return "", err
		}
	}
	if s.PromoteTo != "" || s.Target != "" {
		if err := rt.addPromoteTargetState(ctx, parts, s); err != nil {
			return "", err
		}
	}
	if s.Database != "" {
		if err := rt.addDatabaseState(ctx, parts, "", s.Database); err != nil {
			return "", err
		}
	}
	if s.Candidate {
		if err := rt.addCandidateState(ctx, parts, s.App); err != nil {
			return "", err
		}
	}
	if s.StaticSite {
		if err := rt.addStaticState(ctx, parts, s.App, s.StaticDeploy); err != nil {
			return "", err
		}
	}
	if s.Template != "" {
		if err := rt.addTemplateState(ctx, parts, s.Template); err != nil {
			return "", err
		}
	}
	if err := rt.addContainerState(ctx, parts, s); err != nil {
		return "", err
	}

	var key []byte
	if d, ok := rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		key = d.DeriveKey(heldStateKeyPurpose)
	}
	state, err := encodeHeldState(key, parts)
	if err != nil || s == (heldSubjects{App: req.ResourceName}) {
		return state, err
	}
	return withHeldSubjects(state, s)
}

func withHeldSubjects(state string, s heldSubjects) (string, error) {
	var digests map[string]string
	if err := json.Unmarshal([]byte(state), &digests); err != nil {
		return "", fmt.Errorf("api: encode held subjects: %w", err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("api: encode held subjects: %w", err)
	}
	digests[heldSubjectsKey] = string(raw)
	out, err := json.Marshal(digests)
	if err != nil {
		return "", fmt.Errorf("api: encode app state: %w", err)
	}
	return string(out), nil
}

// currentHeldState recomputes a stored hold's state as it is now.
func (rt *Router) currentHeldState(ctx context.Context, a store.DeployApproval) (string, error) {
	var held map[string]string
	if err := json.Unmarshal([]byte(a.HeldState), &held); err != nil {
		return "", errHeldStateUnreadable
	}
	s, req := heldSubjects{App: a.ServiceName}, agentRequest{ResourceName: a.ServiceName}
	if raw, ok := held[heldSubjectsKey]; ok {
		s = heldSubjects{}
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return "", errHeldStateUnreadable
		}
	}
	return rt.heldStateOf(ctx, req, s)
}

// addAppState adds an app, or each service of a stack, its git source and its compose file.
func (rt *Router) addAppState(ctx context.Context, parts map[string]any, prefix, name string) error {
	// Compose services are stored as <app>-<key>, so a stack is its members.
	var members []string
	if rt.appGroups != nil {
		services, err := rt.appGroups.ListServicesByApp(ctx, name)
		if err != nil {
			return fmt.Errorf("api: list app services for hold: %w", err)
		}
		for _, s := range services {
			members = append(members, s.Name)
		}
		slices.Sort(members)
	}
	found, err := rt.addServiceState(ctx, parts, prefix, name)
	if err != nil {
		return err
	}
	if !found && len(members) == 0 {
		parts[prefix+"app"] = "absent"
	}
	if len(members) > 0 {
		parts[prefix+"services"] = members
	}
	for _, member := range members {
		if member == name {
			continue
		}
		if _, err := rt.addServiceState(ctx, parts, prefix+member+" ", member); err != nil {
			return err
		}
	}

	if rt.gitSources != nil {
		gs, err := rt.gitSources.GetGitSource(ctx, name)
		switch {
		case errors.Is(err, store.ErrGitSourceNotFound):
		case err != nil:
			return fmt.Errorf("api: read git source for hold: %w", err)
		default:
			source := *gs
			source.CreatedAt, source.UpdatedAt = time.Time{}, time.Time{}
			parts[prefix+"git source"] = source
		}
	}
	if revisions := rt.composeRevisionStore(); revisions != nil {
		latest, err := revisions.ListComposeRevisions(ctx, name, 1)
		if err != nil {
			return fmt.Errorf("api: read compose revision for hold: %w", err)
		}
		if len(latest) > 0 {
			parts[prefix+"compose file"] = []any{latest[0].Revision, latest[0].Compose, latest[0].Profiles}
			vars, err := rt.loadComposeVariables(ctx, name, latest[0].Revision)
			if err != nil {
				return errHeldStateUnreadable
			}
			if len(vars) > 0 {
				parts[prefix+"compose variables"] = vars
			}
		}
	}
	return nil
}

// addPromoteTargetState adds the app a promotion would change, resolved the way the handler resolves it.
func (rt *Router) addPromoteTargetState(ctx context.Context, parts map[string]any, s heldSubjects) error {
	targets := []string{}
	if s.Target != "" {
		targets = append(targets, s.Target)
	} else {
		source, err := rt.apps.GetDesiredService(ctx, s.App)
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			return fmt.Errorf("api: read promote source for hold: %w", err)
		}
		envID := s.PromoteTo
		if source != nil && envID == promoteNextEnvironment {
			envID, _ = rt.nextEnvironment(ctx, *source)
		}
		if source != nil && envID != "" && rt.environments != nil {
			env, err := rt.environments.GetEnvironment(ctx, envID)
			if err != nil && !errors.Is(err, store.ErrEnvironmentNotFound) {
				return fmt.Errorf("api: read promote environment for hold: %w", err)
			}
			if err == nil {
				candidates, err := rt.findPromotionCandidates(ctx, s.App, env)
				if err != nil {
					return fmt.Errorf("api: find promote target for hold: %w", err)
				}
				for _, c := range candidates {
					targets = append(targets, c.Name)
				}
				slices.Sort(targets)
			}
		}
	}
	parts["promote target"] = targets
	for _, name := range targets {
		if err := rt.addAppState(ctx, parts, heldPromoteTargetPrefix+name+" ", name); err != nil {
			return err
		}
	}
	return nil
}

// addDatabaseState adds a database's desired state under prefix.
func (rt *Router) addDatabaseState(ctx context.Context, parts map[string]any, prefix, name string) error {
	if rt.databases == nil {
		return errHeldStateUnreadable
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		parts[prefix+"database"] = "absent"
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: read database state for hold: %w", err)
	}
	// Everything not listed here is a setting, so a field added later is covered without editing this.
	rest := *d
	rest.InstanceID, rest.CreatedAt, rest.Engine, rest.Version, rest.NodeID, rest.Suspended = "", "", "", "", "", false
	// Bookkeeping the platform changes on its own.
	rest.HasWriterFence, rest.UpdatedAt, rest.VolumeResolved = false, "", false
	rest.BackupSkippedAt, rest.BackupSkipReason = "", ""
	for part, value := range map[string]any{
		"database":  []string{d.InstanceID, d.CreatedAt},
		"version":   []string{d.Engine, d.Version},
		"placement": d.NodeID,
		"stopped":   d.Suspended,
		"settings":  rest,
	} {
		parts[prefix+part] = value
	}
	return nil
}

func (rt *Router) addCandidateState(ctx context.Context, parts map[string]any, app string) error {
	if rt.candidates == nil {
		return errHeldStateUnreadable
	}
	c, err := rt.candidates.GetDeployCandidate(ctx, app)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		parts["candidate"] = "absent"
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: read candidate for hold: %w", err)
	}
	parts["candidate"] = []string{c.ID, c.Image, c.ImageID, c.CommitSHA, c.StaticDir, c.StaticDigest}
	return nil
}

// addStaticState adds the served site and the files of the deploy that would replace it.
func (rt *Router) addStaticState(ctx context.Context, parts map[string]any, name, deployID string) error {
	if rt.staticSites == nil || rt.deployAttempts == nil {
		return errHeldStateUnreadable
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return fmt.Errorf("api: read static site for hold: %w", err)
	}
	parts["static site"] = "absent"
	for _, site := range sites {
		if site.Name == name {
			site.UpdatedAt = time.Time{}
			parts["static site"] = site
		}
	}
	d, err := rt.deployAttempts.GetDeployAttempt(ctx, deployID)
	if errors.Is(err, store.ErrDeployAttemptNotFound) {
		parts["static deploy"] = "absent"
		return nil
	}
	if err != nil {
		return fmt.Errorf("api: read deploy for hold: %w", err)
	}
	parts["static deploy"] = []string{d.ID, d.ServiceName, d.CommitSHA, d.ImageDigest}
	return nil
}

func (rt *Router) addTemplateState(ctx context.Context, parts map[string]any, id string) error {
	tpl, ok, err := rt.resolveTemplate(ctx, id)
	if err != nil {
		return fmt.Errorf("api: read template for hold: %w", err)
	}
	if !ok {
		parts["template"] = "absent"
		return nil
	}
	parts["template"] = []any{tpl.Compose, tpl.Access, tpl.Mail}
	return nil
}

// addContainerState adds a project, environment or organization and everything deleting it would take,
// resolved by the same scope functions the delete uses.
func (rt *Router) addContainerState(ctx context.Context, parts map[string]any, s heldSubjects) error {
	if s.Project == "" && s.Environment == "" && s.Organization == "" {
		return nil
	}
	if rt.projects == nil || rt.databases == nil || rt.environments == nil {
		return errHeldStateUnreadable
	}
	var scope cascadeScope
	var err error
	switch {
	case s.Project != "":
		scope, err = rt.projectScope(ctx, s.Project)
	case s.Environment != "":
		scope, err = rt.environmentScope(ctx, s.Environment)
	default:
		if rt.organizations == nil {
			return errHeldStateUnreadable
		}
		scope, err = rt.organizationScope(ctx, s.Organization)
		if err == nil {
			err = rt.addOrganizationState(ctx, parts, s.Organization)
		}
	}
	if err != nil {
		return fmt.Errorf("api: read delete scope for hold: %w", err)
	}
	return rt.addScopeState(ctx, parts, scope.deduped())
}

func (rt *Router) addOrganizationState(ctx context.Context, parts map[string]any, id string) error {
	o, err := rt.organizations.GetOrganization(ctx, id)
	if errors.Is(err, store.ErrOrganizationNotFound) {
		parts["organization"] = "absent"
		return nil
	}
	if err != nil {
		return err
	}
	o.UpdatedAt = ""
	parts["organization"] = o
	// Raw stored values: enough to see a change, and they are only ever digested.
	if st, ok := rt.apps.(interface {
		ListOrganizationEnvVars(ctx context.Context, orgID string) (map[string]string, error)
	}); ok {
		vars, err := st.ListOrganizationEnvVars(ctx, id)
		if err != nil {
			return errHeldStateUnreadable
		}
		parts["organization env"] = vars
	}
	return nil
}

func (rt *Router) addScopeState(ctx context.Context, parts map[string]any, scope cascadeScope) error {
	apps := []string{}
	for _, s := range scope.services {
		apps = append(apps, s.Name)
	}
	slices.Sort(apps)
	parts["apps"] = apps
	for _, name := range apps {
		if _, err := rt.addServiceState(ctx, parts, name+" ", name); err != nil {
			return err
		}
	}

	databases := []string{}
	for _, d := range scope.databases {
		databases = append(databases, d.Name)
	}
	slices.Sort(databases)
	parts["databases"] = databases
	for _, name := range databases {
		if err := rt.addDatabaseState(ctx, parts, "database "+name+" ", name); err != nil {
			return err
		}
	}

	envs := slices.Compact(slices.Sorted(slices.Values(scope.environments)))
	parts["environments"] = envs
	for _, id := range envs {
		env, err := rt.environments.GetEnvironment(ctx, id)
		if errors.Is(err, store.ErrEnvironmentNotFound) {
			parts["environment "+id] = "absent"
			continue
		}
		if err != nil {
			return fmt.Errorf("api: read environment for hold: %w", err)
		}
		parts["environment "+id] = env
		if st, ok := rt.apps.(interface {
			ListEnvironmentEnvVars(ctx context.Context, environmentID string) (map[string]string, error)
		}); ok {
			vars, err := st.ListEnvironmentEnvVars(ctx, id)
			if err != nil {
				return errHeldStateUnreadable
			}
			parts["environment "+id+" env"] = vars
		}
	}

	groups := map[string][]string{}
	for _, app := range scope.siteGroups {
		sites, err := rt.ownedStaticSites(ctx, app.ID)
		if err != nil {
			return fmt.Errorf("api: read static sites for hold: %w", err)
		}
		groups[app.Name] = slices.Sorted(slices.Values(sites))
	}
	parts["static site groups"] = groups

	projects := slices.Sorted(slices.Values(scope.projects))
	parts["projects"] = projects
	for _, id := range projects {
		p, err := rt.projects.GetProject(ctx, id)
		if errors.Is(err, store.ErrProjectNotFound) {
			parts["project "+id] = "absent"
			continue
		}
		if err != nil {
			return fmt.Errorf("api: read project for hold: %w", err)
		}
		vars, err := rt.projects.ListProjectEnvVars(ctx, id)
		if err != nil {
			return errHeldStateUnreadable
		}
		parts["project "+id], parts["project "+id+" env"] = p, vars
	}
	return nil
}

// addServiceState adds one service's parts under prefix, and reports whether the service exists.
func (rt *Router) addServiceState(ctx context.Context, parts map[string]any, prefix, name string) (bool, error) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: read app state for hold: %w", err)
	}
	secretValues, unresolved := rt.declaredSecretValues(ctx, *svc)
	if len(unresolved) > 0 {
		return false, errHeldStateUnreadable
	}
	env := store.AppEnvHashes(svc.Name, svc.Env, secretValues)
	maps.Copy(env, store.VaultEnvHashes(svc.Name, svc.VaultEnv))
	// Organization, project and environment variables, as a new container would get them.
	shared := map[string]map[string]string{}
	if err := rt.readSharedTiers(ctx, *svc, shared); err != nil {
		return false, errHeldStateUnreadable
	}
	parts[prefix+"shared env"] = shared
	if ps, ok := rt.apps.(heldProcessReader); ok {
		processes, err := ps.GetServiceProcesses(ctx, name)
		if err != nil {
			return false, fmt.Errorf("api: read app processes for hold: %w", err)
		}
		parts[prefix+"processes"] = processes
	}

	// Everything not listed here is a setting, so a field added later is covered without editing this.
	rest := *svc
	rest.Incarnation, rest.Image, rest.ImageID, rest.ImageIDRef, rest.PullPolicy, rest.RegistryCredentialID = "", "", "", "", "", ""
	rest.Env, rest.SecretEnv, rest.VaultEnv, rest.DatabaseEnv, rest.DatabaseAttachment = nil, nil, nil, nil, nil
	rest.Domains, rest.Replicas, rest.NodeID, rest.Suspended = nil, 0, "", false
	// Bookkeeping the platform changes on its own.
	rest.ReplicaNodes, rest.EnvDirty, rest.RestartNonce, rest.MaintenanceHold, rest.Icon = nil, false, "", "", ""
	rest.Rev, rest.CheckRev, rest.ProcessUpdate, rest.SkipRelease = 0, false, nil, false
	if len(rest.Tolerations) == 0 {
		rest.Tolerations = nil
	}
	if len(rest.Affinity) == 0 {
		rest.Affinity = nil
	}

	for part, value := range map[string]any{
		"app":       svc.Incarnation,
		"image":     []string{svc.Image, svc.ImageID, svc.PullPolicy, svc.RegistryCredentialID},
		"env":       []any{env, svc.SecretEnv, svc.DatabaseEnv, svc.DatabaseAttachment},
		"domains":   svc.Domains,
		"replicas":  svc.Replicas,
		"placement": svc.NodeID,
		"stopped":   svc.Suspended,
		"settings":  rest,
	} {
		parts[prefix+part] = value
	}
	return true, nil
}

// encodeHeldState digests each part, keyed when a server key exists so secrets cannot be guessed from it.
func encodeHeldState(key []byte, parts map[string]any) (string, error) {
	digests := make(map[string]string, len(parts))
	for name, part := range parts {
		raw, err := json.Marshal(part) // map keys are sorted
		if err != nil {
			return "", fmt.Errorf("api: digest app %s: %w", name, err)
		}
		h := sha256.New()
		if key != nil {
			h = hmac.New(sha256.New, key)
		}
		_, _ = h.Write(raw)
		digests[name] = hex.EncodeToString(h.Sum(nil))
	}
	out, err := json.Marshal(digests)
	if err != nil {
		return "", fmt.Errorf("api: encode app state: %w", err)
	}
	return string(out), nil
}

// holdCoverageNote tells an approver when nothing is state checked.
func holdCoverageNote(state string) string {
	if state == "" {
		return "; no state check: later changes are not detected"
	}
	return ""
}

// refusalStatus answers an uncomputable state as a conflict, not as a cap or permission refusal.
func refusalStatus(reason string, fallback int) int {
	if reason == errHeldStateUnreadable.Error() {
		return http.StatusConflict
	}
	return fallback
}

// heldStateMovedError refuses approving a hold whose app changed after it was made.
type heldStateMovedError struct{ decision *deployApprovalDecisionError }

func (e heldStateMovedError) Error() string { return e.decision.Error() }

func (e heldStateMovedError) Unwrap() error { return e.decision }

// checkHeldStateForApproval stops an approval of an app that is no longer what was held.
func (rt *Router) checkHeldStateForApproval(ctx context.Context, a store.DeployApproval) error {
	if a.HeldState == "" {
		return nil
	}
	now, err := rt.currentHeldState(ctx, a)
	if errors.Is(err, errHeldStateUnreadable) {
		return &deployApprovalDecisionError{http.StatusConflict, err.Error()}
	}
	if err != nil {
		return err
	}
	if now == a.HeldState {
		return nil
	}
	return heldStateMovedError{&deployApprovalDecisionError{http.StatusConflict, fmt.Sprintf(
		"not approved: the target changed since this was requested (%s); the agent must send the request again",
		strings.Join(heldStateMoved(a.HeldState, now), ", "))}}
}

// heldStateMoved names the parts that differ between two states.
func heldStateMoved(held, now string) []string {
	var before, after map[string]string
	if json.Unmarshal([]byte(held), &before) != nil || json.Unmarshal([]byte(now), &after) != nil {
		return []string{"state was not recorded"}
	}
	names := maps.Clone(before)
	maps.Copy(names, after)
	var moved []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if before[name] != after[name] {
			moved = append(moved, name)
		}
	}
	return moved
}

// checkSeenState refuses an approval that does not name the state the approver was shown.
func (rt *Router) checkSeenState(ctx context.Context, a store.DeployApproval, seen string) error {
	if a.Action != store.DeployApprovalActionAgentHold || a.HeldState == "" {
		return nil
	}
	if seen == "" {
		return &deployApprovalDecisionError{http.StatusConflict, "state_digest is required: read the approval again and approve the state it shows"}
	}
	now, err := rt.currentHeldState(ctx, a)
	if errors.Is(err, errHeldStateUnreadable) {
		return &deployApprovalDecisionError{http.StatusConflict, err.Error()}
	}
	if err != nil {
		return err
	}
	if seen != heldStateDigest(now) {
		return heldStateMovedError{&deployApprovalDecisionError{http.StatusConflict,
			"not approved: the state you were shown is not the current one; read the approval again"}}
	}
	return nil
}

// withCurrentState adds the digest an approver must send back, left empty when it cannot be computed.
func (rt *Router) withCurrentState(ctx context.Context, a store.DeployApproval, out deployApprovalResource) deployApprovalResource {
	if a.Action != store.DeployApprovalActionAgentHold || a.HeldState == "" || a.Status != store.DeployApprovalStatusPending {
		return out
	}
	now, err := rt.currentHeldState(ctx, a)
	if err != nil {
		rt.logger.Warn("api: read current state of held action failed", slog.String("error", err.Error()), slog.String("id", a.ID))
		return out
	}
	out.CurrentStateDigest = heldStateDigest(now)
	return out
}

// guardReleasedWrites makes the released request's first write fail unless the state still is what was approved.
func (rt *Router) guardReleasedWrites(r *http.Request, req agentRequest, s heldSubjects, approved string) {
	*r = *r.WithContext(store.WithWriteGuard(r.Context(), func(ctx context.Context) error {
		now, err := rt.heldStateOf(ctx, req, s)
		if err != nil {
			return err
		}
		if now != approved {
			return fmt.Errorf("%w (%s); send the request again for a new approval", store.ErrHeldStateMoved, strings.Join(heldStateMoved(approved, now), ", "))
		}
		return nil
	}))
}

// heldStateDigest is the short form of a stored state shown to people and tools.
func heldStateDigest(state string) string {
	if state == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// planStaleResponse is the 409 body when the app moved after an approval was given.
type planStaleResponse struct {
	Error      string   `json:"error"`
	Code       string   `json:"code"`
	ApprovalID string   `json:"approval_id"`
	Moved      []string `json:"moved"`
}

func heldStatus(v agentBudgetVerdict) int {
	if len(v.Moved) > 0 {
		return http.StatusConflict
	}
	return http.StatusAccepted
}

// writeHeld answers a parked request: held when new, plan_stale when an approval no longer covers the app.
func writeHeld(w http.ResponseWriter, v agentBudgetVerdict) {
	if len(v.Moved) == 0 {
		writeJSON(w, http.StatusAccepted, newHeldActionResponse(*v.Held))
		return
	}
	writeJSON(w, http.StatusConflict, planStaleResponse{
		Error: fmt.Sprintf("not executed: the target changed since this was approved (%s); once a person approves %s, send the same request again",
			strings.Join(v.Moved, ", "), v.Held.ID),
		Code: iac.CodePlanStale, ApprovalID: v.Held.ID, Moved: v.Moved,
	})
}
