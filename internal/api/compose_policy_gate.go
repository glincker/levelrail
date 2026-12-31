package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// composeServicePolicyChanged reports whether next differs from prev in
// anything a deploy policy rule reads, so a no-op revision is never blocked.
func composeServicePolicyChanged(prev, next store.DesiredService) bool {
	a, b := deployPolicySubject(prev), deployPolicySubject(next)
	return composeConfigChanged(prev, next) ||
		a.Image != b.Image || max(a.Replicas, 1) != max(b.Replicas, 1) || a.MemoryBytes != b.MemoryBytes ||
		a.NanoCPUs != b.NanoCPUs || a.HasReadiness != b.HasReadiness || !sameHardening(a, b) ||
		!slices.Equal(a.HostMounts, b.HostMounts) ||
		!jsonEqual(prev.Volumes, next.Volumes) ||
		!jsonEqual(prev.DatabaseAttachment, next.DatabaseAttachment)
}

// composePolicyGate runs the deploy policy gate for every service this compose
// apply adds or changes. An approved replay was gated when it was held, and a
// rollback restores a revision that already ran, so neither is blocked.
func (rt *Router) composePolicyGate(w http.ResponseWriter, r *http.Request, previous, services []store.DesiredService, opts composeDeployOpts) bool {
	if opts.approved || opts.source == store.ComposeRevisionSourceRollback {
		return true
	}
	prevByName := make(map[string]store.DesiredService, len(previous))
	for _, p := range previous {
		prevByName[p.Name] = p
	}
	var candidates []store.DesiredService
	for _, svc := range services {
		candidate := svc
		if prev, had := prevByName[svc.Name]; had {
			if !composeServicePolicyChanged(prev, svc) {
				continue
			}
			candidate.ProjectID, candidate.EnvironmentID = prev.ProjectID, prev.EnvironmentID
			// Compose translation drops the attachment, so the saved one decides the backup rule.
			candidate.DatabaseAttachment = prev.DatabaseAttachment
		} else if opts.projectID != "" {
			candidate.ProjectID = opts.projectID
		}
		candidates = append(candidates, candidate)
	}
	return rt.policyGateServices(w, r, candidates, opts.policyOverride)
}

// policyOverrideFromQuery reads the audited escape hatch the deploy endpoints take; the codes are comma separated.
func policyOverrideFromQuery(r *http.Request) policyOverride {
	q := r.URL.Query()
	return policyOverride{
		PolicyOverride: q.Get("override_policy") == "true", PolicyReason: q.Get("override_policy_reason"),
		PolicyCodes: strings.Split(q.Get("override_policy_codes"), ","),
	}
}

// policyGateNewApps gates apps a clone or import is about to create. Their
// volumes start empty and have no backup history, so data is dropped from the
// candidate: spec rules run, require_recent_backup can never deadlock a clone.
func (rt *Router) policyGateNewApps(w http.ResponseWriter, r *http.Request, apps []store.DesiredService) bool {
	candidates := slices.Clone(apps)
	for i := range candidates {
		candidates[i].Volumes, candidates[i].DatabaseAttachment = nil, nil
	}
	return rt.policyGateServices(w, r, candidates, policyOverrideFromQuery(r))
}

// refuseForeignComposeImages refuses an image this server built for an app outside this stack. The services
// of one stack may share a build; what a service runs already stays. True means a response was written.
func (rt *Router) refuseForeignComposeImages(w http.ResponseWriter, r *http.Request, members, services []store.DesiredService) bool {
	var stack []string
	for _, svc := range slices.Concat(members, services) {
		stack = append(stack, svc.Name)
	}
	for _, svc := range services {
		if st, msg := rt.checkRunImage(r.Context(), svc.Name, svc.Image, stack...); st != 0 {
			writeError(w, st, msg)
			return true
		}
	}
	return false
}
