package api

import (
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/store"
)

// composeServicePolicyChanged reports whether next differs from prev in
// anything a deploy policy rule reads, so a no-op revision is never blocked.
func composeServicePolicyChanged(prev, next store.DesiredService) bool {
	a, b := deployPolicySubject(prev), deployPolicySubject(next)
	return composeConfigChanged(prev, next) ||
		a.Image != b.Image || max(a.Replicas, 1) != max(b.Replicas, 1) || a.MemoryBytes != b.MemoryBytes ||
		a.NanoCPUs != b.NanoCPUs || a.HasReadiness != b.HasReadiness ||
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
		if _, ok := rt.policyGate(w, r, candidate, opts.policyOverride); !ok {
			return false
		}
	}
	return true
}

// policyOverrideFromQuery reads the audited escape hatch the deploy endpoints take.
func policyOverrideFromQuery(r *http.Request) policyOverride {
	q := r.URL.Query()
	return policyOverride{PolicyOverride: q.Get("override_policy") == "true", PolicyReason: q.Get("override_policy_reason")}
}

// policyGateNewApps gates apps a clone or import is about to create. Their
// volumes start empty and have no backup history, so data is dropped from the
// candidate: spec rules run, require_recent_backup can never deadlock a clone.
func (rt *Router) policyGateNewApps(w http.ResponseWriter, r *http.Request, apps []store.DesiredService) bool {
	o := policyOverrideFromQuery(r)
	for _, svc := range apps {
		svc.Volumes, svc.DatabaseAttachment = nil, nil
		if _, ok := rt.policyGate(w, r, svc, o); !ok {
			return false
		}
	}
	return true
}
