package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// preGatePreviewContainer writes the gate row before the deploy when the domain claim already exists, so a
// redeploy never routes the host open. A first deploy has no claim yet: the route guard holds it until the gate row exists.
func (rt *Router) preGatePreviewContainer(ctx context.Context, appName, previewName, domain string, s store.PreviewAppSettings) error {
	// ref: c98766e8fc76
	if !s.GateBasicAuth || domain == "" {
		return nil
	}
	lookup, ok := rt.apps.(domainOwnerLookup)
	if !ok {
		return nil
	}
	owner, found, err := lookup.DomainOwnerOf(ctx, domain)
	if err != nil {
		return fmt.Errorf("check owner of %q: %w", domain, err)
	}
	if !found || (owner != previewName && !strings.HasPrefix(owner, previewName+"-")) {
		return nil
	}
	if err := rt.gatePreviewDomain(ctx, appName, domain, s); err != nil {
		return fmt.Errorf("apply basic auth gate: %w", err)
	}
	return nil
}

// closePreviewExposure removes what a failed exposure left behind and returns what is still there.
// The caller must keep the preview recorded (domain included) while the list is not empty.
func (rt *Router) closePreviewExposure(ctx context.Context, appName, previewName, domain string, teardown func() []string) []string {
	left := rt.removePreviewDNS(ctx, store.PreviewEnvironment{AppName: appName, PreviewAppID: previewName, Domain: domain})
	left = append(left, teardown()...)
	if len(left) > 0 {
		rt.logger.Error("api: preview cleanup incomplete, kept for retry", slog.String("preview_app_id", previewName), slog.Any("left", left))
	}
	return left
}

// cleanupPendingReason is the status text for a preview whose teardown must be retried by the sweep.
func cleanupPendingReason(reason string, left []string) string {
	return fmt.Sprintf("%s; cleanup pending, %d resource(s) will be retried: %s", reason, len(left), strings.Join(left, ", "))
}

// PreviewGateRequiredServices lists the service names of previews and branch deploys whose app policy
// puts a basic auth gate in front, so the proxy never routes one of their hosts without a gate row.
func (rt *Router) PreviewGateRequiredServices(ctx context.Context) ([]string, error) {
	if rt.previewEnvironments == nil {
		return nil, nil
	}
	previews, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return nil, fmt.Errorf("list previews: %w", err)
	}
	var branches []store.BranchDeploy
	if rt.branchDeploys != nil {
		if branches, err = rt.branchDeploys.ListBranchDeploys(ctx); err != nil {
			return nil, fmt.Errorf("list branch deploys: %w", err)
		}
	}
	if len(previews) == 0 && len(branches) == 0 {
		return nil, nil
	}
	settings, err := rt.previewEnvironments.ListPreviewAppSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list preview settings: %w", err)
	}
	gated := func(appName string) bool {
		s, ok := settings[appName]
		if !ok {
			s = store.DefaultPreviewAppSettings(appName)
		}
		return s.GateBasicAuth
	}
	ids := map[string]bool{}
	var out []string
	for _, p := range previews {
		if gated(p.AppName) {
			out = append(out, p.PreviewAppID)
			ids[p.PreviewAppID] = true
		}
	}
	for _, b := range branches {
		if gated(b.AppName) {
			out = append(out, b.DeployAppID)
			ids[b.DeployAppID] = true
		}
	}
	// A fanned out service belongs to the preview through its app id, never through a shared name prefix.
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	for _, s := range svcs {
		// A mail inbox is gated even when the app's previews are open.
		if (ids[s.AppID] || isPreviewMail(s)) && !ids[s.Name] {
			out = append(out, s.Name)
		}
	}
	return out, nil
}
