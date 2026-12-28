package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// decodeAppUpdate decodes a PUT body into req and reports which top-level
// keys it carried, so an omitted field keeps its stored value while an
// explicit empty value or null clears it.
func decodeAppUpdate(w http.ResponseWriter, r *http.Request, req *appResource) (map[string]bool, bool) {
	var raw json.RawMessage
	if !decodeReq(w, r, &raw) {
		return nil, false
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil || json.Unmarshal(raw, req) != nil {
		writeError(w, http.StatusBadRequest, msgInvalidRequestBody)
		return nil, false
	}
	sent := make(map[string]bool, len(keys))
	for k := range keys {
		// encoding/json folds names with Unicode simple folding (EqualFold), so a
		// lowercase pass would miss keys such as a long s and drop a sent field.
		for _, name := range appUpdateFields {
			if strings.EqualFold(k, name) {
				sent[name] = true
			}
		}
	}
	return sent, true
}

// appUpdateFields lists the keys mergeOmittedAppFields can fill from storage.
var appUpdateFields = []string{
	"image", "port", "host_port", "published_ports", "bind_address", "domains", "env",
	"resources", "health", "hooks", "strategy", "replicas", "icon", "next_cache", "next_image_cache", "labels", "command", "entrypoint", "tolerations", "affinity", "dns_names",
	"registry_credential",
}

// mergeOmittedAppFields fills every settable field the body left out with
// the stored value, the one place PUT's omitted-versus-empty rule lives.
func mergeOmittedAppFields(req *appResource, existing store.DesiredService, sent map[string]bool) {
	keep := func(key string, apply func()) {
		if !sent[key] {
			apply()
		}
	}
	keep("image", func() { req.Image = existing.Image })
	keep("port", func() { req.Port = existing.Port })
	keep("host_port", func() { req.HostPort = existing.HostPort })
	keep("published_ports", func() { req.PublishedPorts = existing.PublishedPorts })
	keep("bind_address", func() { req.BindAddress = existing.BindAddress })
	keep("domains", func() { req.Domains = existing.Domains })
	keep("env", func() { req.Env = existing.Env })
	keep("resources", func() { req.Resources = existing.Resources })
	keep("health", func() { req.Health = existing.Health })
	keep("hooks", func() { req.Hooks = existing.Hooks })
	keep("strategy", func() { req.Strategy = existing.Strategy })
	keep("replicas", func() { req.Replicas = existing.Replicas })
	keep("icon", func() { req.Icon = existing.Icon })
	keep("next_cache", func() { req.NextCache = existing.NextCache })
	keep("next_image_cache", func() { req.NextImageCache = existing.NextImageCache })
	keep("labels", func() { req.Labels = existing.Labels })
	keep("command", func() { req.Command = existing.Command })
	keep("entrypoint", func() { req.Entrypoint = existing.Entrypoint })
	keep("tolerations", func() { req.Tolerations, _ = placement.DecodeRules(existing.Tolerations, nil) })
	keep("dns_names", func() { req.DNSNames = existing.InternalDNSNames })
	keep("affinity", func() { _, req.Affinity = placement.DecodeRules(nil, existing.Affinity) })
}

// Host directories are root's to hand out, so only root may choose what runs beside them.
func (rt *Router) refuseBindMountRun(w http.ResponseWriter, r *http.Request, mounts []store.ServiceBindMount, chosen bool) bool {
	if !chosen || len(mounts) == 0 || rt.callerHasAbility(r, AbilityRoot) {
		return false
	}
	writeError(w, http.StatusForbidden, "this app mounts host directories: changing what it runs needs the root ability")
	return true
}

// A copy runs under a name its creator picked, so it only keeps host directories for root.
func (rt *Router) dropBindMountsUnlessRoot(r *http.Request, svc *store.DesiredService) {
	if !rt.callerHasAbility(r, AbilityRoot) {
		svc.BindMounts = nil
	}
}

// Carries stored fields the PUT body cannot express, since SaveDesiredService rewrites every column.
// secret_env and vault_env clear only on [] or {}: absent or null keeps them, so no client drops a secret binding by accident.
func preserveUnsentAppFields(desired *store.DesiredService, existing store.DesiredService, req appResource, imageChanged bool) {
	desired.DatabaseEnv = existing.DatabaseEnv
	desired.Workload, desired.PerNodeDrain, desired.InitContainers = existing.Workload, existing.PerNodeDrain, existing.InitContainers
	desired.Sidecars = existing.Sidecars
	desired.TemplateID = existing.TemplateID
	desired.Volumes = existing.Volumes
	desired.BindMounts = existing.BindMounts
	if req.Entrypoint == nil {
		desired.Entrypoint = existing.Entrypoint
	}
	desired.User, desired.WorkingDir = existing.User, existing.WorkingDir
	desired.Runtime = existing.Runtime
	desired.PullPolicy = existing.PullPolicy
	desired.RegistryCredentialID = existing.RegistryCredentialID
	desired.DependsOn = existing.DependsOn
	desired.DependsOnHealthy = existing.DependsOnHealthy
	desired.Health = store.KeepComposeHealth(desired.Health, existing.Health)
	// Grants follow the template's own image and command; either changing drops them.
	if !imageChanged && slices.Equal(desired.Command, existing.Command) && slices.Equal(desired.Entrypoint, existing.Entrypoint) {
		desired.GrantedCaps = existing.GrantedCaps
		if desired.Port != existing.Port || !slices.Equal(desired.PublishedPorts, existing.PublishedPorts) {
			desired.GrantedCaps = withoutHostGrants(existing.GrantedCaps)
		}
	}
	if !imageChanged {
		desired.ImageID, desired.ImageIDRef = existing.ImageID, existing.ImageIDRef
	}
	desired.VaultEnv = existing.VaultEnv
	if req.VaultEnv != nil {
		desired.VaultEnv = make(map[string]store.VaultEnvRef, len(req.VaultEnv))
		for k, v := range req.VaultEnv {
			desired.VaultEnv[k] = v.store()
		}
	}
	if req.SecretEnv == nil {
		desired.SecretEnv = existing.SecretEnv
		return
	}
	required := make(map[string]bool, len(existing.SecretEnv))
	for _, ref := range existing.SecretEnv {
		required[ref.Name] = ref.Required
	}
	refs := store.SecretEnvRefsFromNames(unionSecretEnvNames(req.SecretEnv, nil))
	for i := range refs {
		refs[i].Required = required[refs[i].Name]
	}
	desired.SecretEnv = refs
}

// withoutHostGrants drops host network and device tokens, which are only valid for the ports they were approved with.
func withoutHostGrants(caps []string) []string {
	var out []string
	for _, g := range caps {
		if !dockerguard.IsHostNetworkGrant(g) && !dockerguard.IsDeviceGrant(g) {
			out = append(out, g)
		}
	}
	return out
}

// reservedLabels are the labels only the platform may set.
func reservedLabels(labels map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range labels {
		if strings.HasPrefix(k, spec.ReservedLabelPrefix) {
			out[k] = v
		}
	}
	return out
}

// withoutStoredLabels drops keys a client echoed back unchanged from stored.
func withoutStoredLabels(labels, stored map[string]string) map[string]string {
	if len(stored) == 0 {
		return labels
	}
	out := maps.Clone(labels)
	maps.DeleteFunc(out, func(k, v string) bool {
		s, ok := stored[k]
		return ok && s == v
	})
	return out
}

func withStoredLabels(labels, stored map[string]string) map[string]string {
	if len(stored) == 0 {
		return labels
	}
	out := make(map[string]string, len(labels)+len(stored))
	maps.Copy(out, labels)
	maps.Copy(out, stored)
	return out
}
