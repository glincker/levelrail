package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

// imagePolicyRules judge the image itself, which an app built from its
// repository does not have when it is planned.
var imagePolicyRules = []string{
	policy.RuleAllowedRegistries, policy.RuleForbidLatestTag, policy.RuleRequireDigest,
	policy.RuleRequireSignature, policy.RuleProvenanceCommit,
}

func uncheckedImageRules(set policy.Set) []iac.PolicyFinding {
	// ref: 39e5004859fa
	var out []iac.PolicyFinding
	for _, id := range imagePolicyRules {
		if r, ok := set[id]; ok && r.Mode != "" && r.Mode != policy.ModeOff {
			out = append(out, iac.PolicyFinding{Code: id, AboutImage: true})
		}
	}
	return out
}

// authorizeSourceConnection writes the refusal for a git connection the caller
// may not attach, or whose login would be sent to another host.
func (rt *Router) authorizeSourceConnection(w http.ResponseWriter, r *http.Request, id, repoURL string) bool {
	if id == "" {
		return true
	}
	if !gitHubAppTokenAllowed(r.Context()) {
		writeError(w, http.StatusForbidden, gitConnAdminOnly)
		return false
	}
	conn, err := rt.gitConns.GetGitConnection(r.Context(), id)
	if errors.Is(err, store.ErrGitConnectionNotFound) {
		writeError(w, http.StatusBadRequest, "git connection not found")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: load git connection failed", err)
		return false
	}
	if !onConnectionHost(repoURL, conn) {
		writeError(w, http.StatusBadRequest, "the git connection belongs to another host than repo_url")
		return false
	}
	return true
}

// iacSourceAccess answers before an apply writes anything whether the caller
// could connect a repository to the app and start its build.
func (rt *Router) iacSourceAccess(r *http.Request) iac.SourceAccessFunc {
	return func(t iac.AppTarget, connection bool) error {
		if connection && !gitHubAppTokenAllowed(r.Context()) {
			return errors.New(gitConnAdminOnly)
		}
		for _, ability := range []string{AbilityWriteSensitive, AbilityDeploy} {
			if !rt.iacMayTouchApp(r, ability, t) {
				return errors.New("connecting a repository to app " + t.App + " needs the " + ability + " ability on it, its project and its environment")
			}
		}
		return nil
	}
}

// iacSnapshotAccess is iacSourceAccess for the pre-deploy snapshot policy.
func (rt *Router) iacSnapshotAccess(r *http.Request) func(iac.AppTarget) error {
	return func(t iac.AppTarget) error {
		if !rt.iacMayTouchApp(r, AbilityDeploy, t) {
			return errors.New("setting the pre-deploy snapshot of app " + t.App + " needs the " + AbilityDeploy + " ability on it, its project and its environment")
		}
		return nil
	}
}

// iacCIGate asks what saving wait_for_ci would ask, for a source not saved yet.
func (rt *Router) iacCIGate(r *http.Request) iac.CIGateFunc {
	return func(repository, connectionID string) error {
		gs := store.GitSource{RepoURL: repository, ConnectionID: connectionID, AppAuth: gitHubAppTokenAllowed(r.Context())}
		if status, msg := rt.ciGateUnavailableFor(r.Context(), &gs); status != 0 {
			return errors.New(msg)
		}
		return nil
	}
}

// iacMayTouchApp judges a live app by the gate of its own routes, plus the
// project and environment it moves to. A name with no app yet is judged by the
// place it is created in and by explicit denies on the name.
func (rt *Router) iacMayTouchApp(r *http.Request, ability string, t iac.AppTarget) bool {
	projectID, environmentID := t.ProjectID, t.EnvironmentID
	svc, err := rt.apps.GetDesiredService(r.Context(), t.App)
	switch {
	case err == nil:
		if !rt.callerCan(r, ability)(t.App) {
			return false
		}
		if projectID == svc.ProjectID {
			projectID = ""
		}
		if environmentID == svc.EnvironmentID {
			environmentID = ""
		}
		if projectID == "" && environmentID == "" {
			return true
		}
	case !errors.Is(err, store.ErrServiceNotFound) || !rt.callerHasAbility(r, ability):
		return false
	default:
		var ok bool
		if projectID, environmentID, ok = rt.iacCreatePlace(r, t); !ok {
			return false
		}
	}
	c, err := rt.newRefCaller(r)
	if err != nil {
		return false
	}
	if svc == nil {
		if matched, allowed := evaluatePolicies(c.policies, ability, "app:"+t.App); matched && !allowed {
			return false
		}
	}
	if projectID != "" {
		if ok, err := rt.projectRefAllowed(r.Context(), c, ability, projectID); err != nil || !ok {
			return false
		}
	}
	if environmentID != "" {
		if ok, err := rt.environmentRefAllowed(r.Context(), c, ability, environmentID); err != nil || !ok {
			return false
		}
	}
	return true
}

// iacCreatePlace is where creating the app puts it: the switcher's project when
// none is named, and the project's unprotected default environment.
func (rt *Router) iacCreatePlace(r *http.Request, t iac.AppTarget) (projectID, environmentID string, ok bool) {
	projectID, environmentID = t.ProjectID, t.EnvironmentID
	if t.Project == "" {
		// Apply forwards the cookie to the create, never the scope header.
		if c, err := r.Cookie(scopeProjectCookie); err == nil {
			projectID = strings.TrimSpace(c.Value)
		}
		if rt.authorizeProjectAssignment(r.Context(), projectID) != nil {
			return "", "", false
		}
	}
	s, has := rt.defaultEnvStore()
	if projectID == "" || t.Environment != "" || !has {
		return projectID, environmentID, true
	}
	id, err := s.DefaultEnvironmentID(r.Context(), projectID)
	if err != nil || id == "" {
		return projectID, "", err == nil
	}
	env, err := rt.environments.GetEnvironment(r.Context(), id)
	if err != nil {
		return "", "", false
	}
	if !env.Protected {
		environmentID = id
	}
	return projectID, environmentID, true
}
