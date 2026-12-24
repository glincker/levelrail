package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionPreviewGateRevealed = "preview_gate.revealed"
	auditActionPreviewGateRotated  = "preview_gate.rotated"
	errCodeGatePasswordNotGen      = "gate_password_not_generated" //nolint:gosec // an error code, not a credential
)

type previewGateRevealResource struct {
	Username         string `json:"username"`
	Password         string `json:"password"`
	Generated        bool   `json:"generated"`
	HideAfterSeconds int    `json:"hide_after_seconds"`
}

type previewGateRotateResource struct {
	Rotated         bool `json:"rotated"`
	PreviewsUpdated int  `json:"previews_updated"`
	// FailedDomains lists gated previews that still hold the old password until their next deploy.
	FailedDomains []string `json:"failed_domains,omitempty"`
	// KeptDomains lists preview hosts with their own password, which rotate never replaces.
	KeptDomains []string `json:"kept_domains,omitempty"`
}

// handleRevealPreviewGatePassword returns the generated preview gate password after step-up,
// audited without the value (POST .../preview-policy/reveal-gate-password). Operator set ones are never readable.
func (rt *Router) handleRevealPreviewGatePassword(w http.ResponseWriter, r *http.Request) {
	// ref: fd834a9589ea
	noStore(w)
	name := r.PathValue("name")
	var req revealRequest
	if !decodeRevealBody(w, r, &req) {
		return
	}
	if refuseReservedApp(w, name) {
		return
	}
	// Restricted agents lose reveal even when the route ability matched.
	if !rt.callerHasAbility(r, AbilityReadSensitive) {
		writeError(w, http.StatusForbidden, "insufficient ability")
		return
	}
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	actor, ok := rt.authorizeReveal(w, r, name, stepUpActionReveal, req.StepUp, revealOptions{})
	if !ok {
		return
	}
	password := rt.revealablePreviewGatePassword(r.Context(), name)
	if password == "" {
		writeCodedError(w, http.StatusConflict, errCodeGatePasswordNotGen, "this preview password was set by an operator and cannot be read back, rotate it to get a generated one")
		return
	}
	rt.saveEnvAudit(r.Context(), r, actor, auditActionPreviewGateRevealed, "apps/"+name+"/preview-policy/gate-password", http.StatusOK)
	rt.logger.Info("api: preview gate password revealed", slog.String("name", name), slog.String("actor_id", actor.id), slog.String("method", actor.method))
	writeJSON(w, http.StatusOK, previewGateRevealResource{
		Username: rt.previewSettings(r.Context(), name).GateUsername, Password: password, Generated: true,
		HideAfterSeconds: int(revealHideAfter().Seconds()),
	})
}

// revealablePreviewGatePassword returns the password only while it is the generated one, else "".
// Locked so an operator set cannot land between the marker check and the read.
func (rt *Router) revealablePreviewGatePassword(ctx context.Context, appName string) string {
	defer store.LockPreviewGate()()
	service := previewGateSecretPrefix + appName
	if exists, _ := rt.secrets.Exists(ctx, service, previewGateSecretKey); !exists || !rt.previewGatePasswordIsGenerated(ctx, appName) {
		return ""
	}
	password, _ := rt.secrets.Resolve(ctx, service, previewGateSecretKey)
	return password
}

// handleRotatePreviewGatePassword replaces the generated preview gate password and pushes it
// to every gated preview and branch deploy of the app (POST .../preview-policy/rotate-gate-password), after step-up.
func (rt *Router) handleRotatePreviewGatePassword(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	name := r.PathValue("name")
	var req revealRequest
	if !decodeRevealBody(w, r, &req) {
		return
	}
	if refuseReservedApp(w, name) {
		return
	}
	if rt.secrets == nil || rt.domainBasicAuthSecrets == nil || rt.domainBasicAuth == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	actor, ok := rt.authorizeReveal(w, r, name, stepUpActionManage, req.StepUp, revealOptions{ignoreLock: true, ignorePolicy: true})
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := rt.replacePreviewGatePassword(ctx, name)
	if err != nil {
		rt.internalError(w, "api: rotate preview gate password", err, slog.String("name", name))
		return
	}
	rt.applyAccessChange(ctx, res.updated...)
	updated, failed := len(res.updated), res.failed
	rt.saveEnvAudit(ctx, r, actor, auditActionPreviewGateRotated, "apps/"+name+"/preview-policy/gate-password", http.StatusOK)
	rt.logger.Info("api: preview gate password rotated", slog.String("name", name), slog.String("actor_id", actor.id), slog.Int("previews_updated", updated))
	writeJSON(w, http.StatusOK, previewGateRotateResource{Rotated: true, PreviewsUpdated: updated, FailedDomains: failed, KeptDomains: res.kept})
}

// replacePreviewGatePassword overwrites in place, so a failed rotate keeps the old password.
// Password before marker: a failure in between never marks an operator password as readable.
func (rt *Router) replacePreviewGatePassword(ctx context.Context, appName string) (gateResync, error) {
	password, err := randomPreviewGatePassword()
	if err != nil {
		return gateResync{}, fmt.Errorf("generate gate password: %w", err)
	}
	defer store.LockPreviewGate()()
	service := previewGateSecretPrefix + appName
	old, err := rt.currentPreviewGatePasswordLocked(ctx, appName)
	if err != nil {
		return gateResync{}, err
	}
	if err := rt.markPreviewGateCopiesLocked(ctx, appName, old); err != nil {
		return gateResync{}, err
	}
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateSecretKey, password, true); err != nil {
		return gateResync{}, fmt.Errorf("store generated gate password: %w", err)
	}
	if err := rt.secrets.SetValueGuarded(ctx, service, previewGateGeneratedKey, "1", true); err != nil {
		return gateResync{}, fmt.Errorf("mark generated gate password: %w", err)
	}
	return rt.resyncGatedPreviewsLocked(ctx, appName, old, password)
}

type gateResync struct {
	updated []string
	failed  []string
	kept    []string
}

// currentPreviewGatePasswordLocked is the app's preview password, empty when it has none.
func (rt *Router) currentPreviewGatePasswordLocked(ctx context.Context, appName string) (string, error) {
	service := previewGateSecretPrefix + appName
	exists, err := rt.secrets.Exists(ctx, service, previewGateSecretKey)
	if err != nil || !exists {
		return "", err
	}
	password, err := rt.secrets.Resolve(ctx, service, previewGateSecretKey)
	if err != nil {
		return "", fmt.Errorf("read gate password: %w", err)
	}
	return password, nil
}

// previewGateCopyLocked reports whether domain has a stored password and whether the preview gate owns it.
// The writer marker decides; a copy from before it existed counts only while it equals the app's password.
func (rt *Router) previewGateCopyLocked(ctx context.Context, domain, appPassword string) (managed, exists bool, err error) {
	key := store.DomainBasicAuthSecretsKey(domain)
	if exists, err = rt.secrets.Exists(ctx, key, store.DomainBasicAuthPasswordEnvKey); err != nil || !exists {
		return false, exists, err
	}
	marked, err := rt.secrets.Exists(ctx, key, store.PreviewGateCopyEnvKey)
	if err != nil {
		return false, true, err
	}
	if marked {
		writer, err := rt.secrets.Resolve(ctx, key, store.PreviewGateCopyEnvKey)
		return err == nil && writer == store.PreviewGateCopyByGate, true, err
	}
	current, err := rt.secrets.Resolve(ctx, key, store.DomainBasicAuthPasswordEnvKey)
	return err == nil && appPassword != "" && current == appPassword, true, err
}

// writePreviewGateCopyLocked marks before writing, so a half finished write is still retried.
func (rt *Router) writePreviewGateCopyLocked(ctx context.Context, domain, password string) error {
	key := store.DomainBasicAuthSecretsKey(domain)
	if err := rt.domainBasicAuthSecrets.SetValue(ctx, key, store.PreviewGateCopyEnvKey, store.PreviewGateCopyByGate); err != nil {
		return err
	}
	return rt.domainBasicAuthSecrets.SetValue(ctx, key, store.DomainBasicAuthPasswordEnvKey, password)
}

// markPreviewGateCopiesLocked claims every gated copy of old before the app password changes, so a copy
// that a failed resync leaves behind is still recognised on retry.
func (rt *Router) markPreviewGateCopiesLocked(ctx context.Context, appName, old string) error {
	if old == "" || rt.domainBasicAuth == nil || rt.domainBasicAuthSecrets == nil {
		return nil
	}
	hosts, err := rt.previewGateHosts(ctx, appName)
	if err != nil {
		return err
	}
	for _, domain := range hosts {
		_, gated, err := rt.domainBasicAuth.GetDomainBasicAuth(ctx, domain)
		if err != nil {
			return fmt.Errorf("read gate of %q: %w", domain, err)
		}
		if !gated {
			continue
		}
		managed, _, err := rt.previewGateCopyLocked(ctx, domain, old)
		if err != nil {
			return fmt.Errorf("read gate password of %q: %w", domain, err)
		}
		if !managed {
			continue
		}
		key := store.DomainBasicAuthSecretsKey(domain)
		if err := rt.domainBasicAuthSecrets.SetValue(ctx, key, store.PreviewGateCopyEnvKey, store.PreviewGateCopyByGate); err != nil {
			return fmt.Errorf("mark gate password of %q: %w", domain, err)
		}
	}
	return nil
}

// resyncGatedPreviewsLocked rewrites the password and username of every host the preview gate manages, and
// keeps hosts with their own password. The caller holds store.LockPreviewGate and applies the change after.
func (rt *Router) resyncGatedPreviewsLocked(ctx context.Context, appName, old, password string) (gateResync, error) {
	var res gateResync
	if rt.domainBasicAuth == nil || rt.domainBasicAuthSecrets == nil {
		return res, nil
	}
	hosts, err := rt.previewGateHosts(ctx, appName)
	if err != nil {
		return res, err
	}
	username := rt.previewSettings(ctx, appName).GateUsername
	for _, domain := range hosts {
		auth, gated, gerr := rt.domainBasicAuth.GetDomainBasicAuth(ctx, domain)
		if gerr != nil {
			res.failed = append(res.failed, domain)
		}
		if gerr != nil || !gated {
			continue
		}
		managed, _, err := rt.previewGateCopyLocked(ctx, domain, old)
		if err == nil && !managed {
			res.kept = append(res.kept, domain)
			continue
		}
		if err == nil {
			err = rt.writePreviewGateCopyLocked(ctx, domain, password)
		}
		if err == nil && username != "" && auth.Username != username {
			err = rt.domainBasicAuth.SetDomainBasicAuth(ctx, domain, username)
		}
		if err != nil {
			rt.logger.Warn("api: preview gate: update preview password failed", slog.String("error", err.Error()), slog.String("domain", domain))
			res.failed = append(res.failed, domain)
			continue
		}
		res.updated = append(res.updated, domain)
	}
	sort.Strings(res.updated)
	sort.Strings(res.failed)
	sort.Strings(res.kept)
	return res, nil
}

// previewGateHosts lists every stored host of the app's previews and branch deploys, including each
// service fanned out under them, matched by app id as PreviewGateRequiredServices does.
func (rt *Router) previewGateHosts(ctx context.Context, appName string) ([]string, error) {
	ids, hosts := map[string]bool{}, map[string]bool{}
	// A failed or half removed row may name a host it does not hold, so it only counts where it still owns the claim.
	add := func(id, domain, status string) {
		ids[id] = true
		if domain != "" && ((status != store.PreviewStatusFailed && status != store.PreviewStatusRemoving) || rt.previewOwnsDomain(ctx, id, domain)) {
			hosts[domain] = true
		}
	}
	if rt.previewEnvironments != nil {
		previews, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
		if err != nil {
			return nil, fmt.Errorf("list previews: %w", err)
		}
		for _, p := range previews {
			if p.AppName == appName {
				add(p.PreviewAppID, p.Domain, p.Status)
			}
		}
	}
	if rt.branchDeploys != nil {
		branches, err := rt.branchDeploys.ListBranchDeploysByApp(ctx, appName)
		if err != nil {
			return nil, fmt.Errorf("list branch deploys: %w", err)
		}
		for _, b := range branches {
			add(b.DeployAppID, b.Domain, b.Status)
		}
	}
	if len(ids) > 0 {
		services, err := rt.apps.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list services: %w", err)
		}
		for _, s := range services {
			if ids[s.AppID] || ids[s.Name] {
				for _, d := range s.Domains {
					hosts[d] = true
				}
			}
		}
	}
	out := make([]string, 0, len(hosts))
	for d := range hosts {
		out = append(out, d)
	}
	return out, nil
}

func (rt *Router) previewOwnsDomain(ctx context.Context, id, domain string) bool {
	lookup, ok := rt.apps.(domainOwnerLookup)
	if !ok {
		return false
	}
	owner, found, err := lookup.DomainOwnerOf(ctx, domain)
	return err == nil && found && (owner == id || strings.HasPrefix(owner, id+"-"))
}

// removePreviewPasswordGates opens the app's previews when its gate is turned off. Only what the preview gate
// wrote is removed, including a secret left without its row. kept hosts stay behind their own password.
func (rt *Router) removePreviewPasswordGates(ctx context.Context, appName string) (removed, kept []string, err error) {
	if rt.secrets == nil || rt.domainBasicAuth == nil || rt.domainBasicAuthSecrets == nil {
		return nil, nil, nil
	}
	defer store.LockPreviewGate()()
	password, err := rt.currentPreviewGatePasswordLocked(ctx, appName)
	if err != nil {
		return nil, nil, err
	}
	hosts, err := rt.previewGateHosts(ctx, appName)
	if err != nil {
		return nil, nil, err
	}
	inboxes, err := rt.previewMailDomains(ctx)
	if err != nil {
		return nil, nil, err
	}
	var left []string
	for _, domain := range hosts {
		if inboxes[domain] {
			continue
		}
		_, gated, gerr := rt.domainBasicAuth.GetDomainBasicAuth(ctx, domain)
		managed, _, cerr := rt.previewGateCopyLocked(ctx, domain, password)
		switch {
		case gerr != nil || cerr != nil:
			left = append(left, domain)
		case !managed:
			if gated {
				kept = append(kept, domain)
			}
		case len(rt.removePreviewGates(ctx, []string{domain})) > 0:
			left = append(left, domain)
		case gated:
			removed = append(removed, domain)
		}
	}
	sort.Strings(kept)
	if len(left) > 0 {
		sort.Strings(left)
		return removed, kept, fmt.Errorf("gate still on %s", strings.Join(left, ", "))
	}
	return removed, kept, nil
}
