package api

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// tlsHostApps maps certificate hosts to the apps serving them; a wildcard covers every owned host under it.
func tlsHostApps(owners map[string][]string, hosts []string) []string {
	// ref: 16be22b71291
	seen := map[string]bool{}
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		for _, a := range owners[h] {
			seen[a] = true
		}
		if suffix, ok := strings.CutPrefix(h, "*"); ok && strings.HasPrefix(suffix, ".") {
			for oh, apps := range owners {
				if strings.HasSuffix(oh, suffix) {
					for _, a := range apps {
						seen[a] = true
					}
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// tlsCallerRestricted reports whether deny policies or environment and team scope can narrow the caller.
func (rt *Router) tlsCallerRestricted(ctx context.Context, ptype, pid string, policies []store.Policy) bool {
	if len(policies) > 0 {
		return true
	}
	vis, err := rt.principalVisibility(ctx, ptype, pid)
	if err != nil || vis.Restricted {
		return true
	}
	teams, err := rt.principalTeamScope(ctx, ptype, pid)
	return err != nil || teams != nil
}

// tlsHostsAllowed runs the per-app deny and hidden check on every app that serves hosts.
// Unresolvable coverage fails closed for a restricted caller.
func (rt *Router) tlsHostsAllowed(r *http.Request, hosts []string, resolveErr error) (bool, error) {
	var apps []string
	if resolveErr == nil {
		owners, oerr := rt.domainOwners(r.Context())
		if oerr != nil {
			resolveErr = oerr
		} else {
			apps = tlsHostApps(owners, hosts)
		}
	}
	return rt.tlsAppsAllowed(r, apps, resolveErr)
}

func (rt *Router) tlsAppsAllowed(r *http.Request, apps []string, resolveErr error) (bool, error) {
	ctx := r.Context()
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return false, err
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, ptype, pid)
	if err != nil {
		return false, err
	}
	if resolveErr != nil {
		return !rt.tlsCallerRestricted(ctx, ptype, pid, policies), nil
	}
	for _, app := range apps {
		allowed, hidden, err := rt.authorizeResourceInEnvironment(ctx, ptype, pid, abilities, policies, AbilityRoot, resourcePrefixApp+app)
		if err != nil {
			return false, err
		}
		if !allowed || hidden {
			return false, nil
		}
	}
	return true, nil
}

// tlsLibraryCertHosts is the hosts a library certificate serves now plus every name its
// active version and the given versions cover.
func (rt *Router) tlsLibraryCertHosts(ctx context.Context, id string, versions ...int) ([]string, error) {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return nil, nil
	}
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		return nil, err
	}
	hosts := slices.Clone(served[id])
	c, found, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		return nil, err
	}
	if found {
		hosts = append(hosts, c.Active.SANs...)
	}
	if len(versions) == 0 {
		return hosts, nil
	}
	vs, err := s.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		if slices.Contains(versions, v.Version) {
			hosts = append(hosts, v.SANs...)
		}
	}
	return hosts, nil
}

// guardTLSLibraryCert answers 404 and returns false when the caller cannot see an app the certificate covers.
// extra names are SANs of an incoming or target version.
func (rt *Router) guardTLSLibraryCert(w http.ResponseWriter, r *http.Request, id string, extra ...string) bool {
	var hosts []string
	var rerr error
	if id != "" {
		hosts, rerr = rt.tlsLibraryCertHosts(r.Context(), id)
	}
	return rt.guardTLSHosts(w, r, append(hosts, extra...), rerr)
}

func (rt *Router) guardTLSHosts(w http.ResponseWriter, r *http.Request, hosts []string, resolveErr error) bool {
	ok, err := rt.tlsHostsAllowed(r, hosts, resolveErr)
	if err != nil {
		rt.internalError(w, "api: tls app access check failed", err)
		return false
	}
	if !ok {
		writeError(w, http.StatusNotFound, "certificate not found")
		return false
	}
	return true
}
