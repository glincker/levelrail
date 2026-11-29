package api

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/previewnames"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// previewDomainRaw is the stored preview domain as set, whatever its safety.
func (rt *Router) previewDomainRaw(ctx context.Context) string {
	if rt.runtimeSettings == nil {
		return ""
	}
	return strings.Trim(strings.ToLower(strings.TrimSpace(rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomain))), ".")
}

// previewDomainSetting is the effective preview domain, empty when the feature is off. A value
// that reached the setting by the generic API or the env seed is ignored when it is unsafe.
func (rt *Router) previewDomainSetting(ctx context.Context) string {
	domain := rt.previewDomainRaw(ctx)
	if domain == "" {
		return ""
	}
	primary := ""
	if rt.ingressSettings != nil {
		if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil {
			primary = s.PrimaryDomain
		}
	}
	if why := previewDomainStructureError(domain, primary); why != "" {
		rt.warnPreviewDomainOnce(domain, why)
		return ""
	}
	return domain
}

// previewNamePolicy reads the live naming settings. The dashboard label is always reserved.
func (rt *Router) previewNamePolicy(ctx context.Context) previewnames.Policy {
	p := previewnames.Policy{
		Reserved:    rt.runtimeSettings.List(ctx, runtimesettings.KeyPreviewsDomainReserved),
		MaxAttempts: rt.runtimeSettings.Int(ctx, runtimesettings.KeyPreviewsDomainCollisions),
	}
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && s.PrimaryDomain != "" {
		p.DashboardLabel = strings.SplitN(strings.ToLower(s.PrimaryDomain), ".", 2)[0]
	}
	return p
}

// previewHostTaken reports whether host belongs to another app, preview or branch deploy.
// self is the service name that is allowed to keep its own host. A store error is returned, never
// read as "taken", so an outage cannot hand out a numbered name for the wrong reason.
func (rt *Router) previewHostTaken(ctx context.Context, host, self string) (bool, error) {
	if rt.domains != nil {
		owner, err := rt.primaryDomainOwner(ctx, host)
		if err != nil {
			return false, err
		}
		if owner != "" && owner != self {
			return true, nil
		}
	}
	if rt.previewEnvironments != nil {
		all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
		if err != nil {
			return false, err
		}
		for _, p := range all {
			if strings.EqualFold(p.Domain, host) && p.PreviewAppID != self && previewAppName(p.AppName, p.PRNumber) != self {
				return true, nil
			}
		}
	}
	if rt.branchDeploys != nil {
		all, err := rt.branchDeploys.ListBranchDeploys(ctx)
		if err != nil {
			return false, err
		}
		for _, b := range all {
			if strings.EqualFold(b.Domain, host) && b.DeployAppID != self {
				return true, nil
			}
		}
	}
	return false, nil
}

// assignPreviewLabel runs previewnames.Assign and keeps store errors apart from a full name space.
func (rt *Router) assignPreviewLabel(ctx context.Context, in previewnames.Input, domain, self string) (string, error) {
	var storeErr error
	label, err := previewnames.Assign(in, rt.previewNamePolicy(ctx), func(l string) bool {
		taken, terr := rt.previewHostTaken(ctx, previewnames.Host(l, domain), self)
		if terr != nil && storeErr == nil {
			storeErr = terr
		}
		return taken
	})
	if storeErr != nil {
		return "", fmt.Errorf("check preview name: %w", storeErr)
	}
	return label, err
}

// previewHostChoice is the host picked once per deploy, so the forge URL, the env and the
// deployed domain cannot differ when a setting changes mid deploy.
type previewHostChoice struct {
	Host string
	Err  error
}

// previewDomainHost returns the host under the preview domain for one pull request. ok is false
// when the feature is off. A stored host is reused only while it is one label under the current
// preview domain, so a changed domain or a freshly enabled feature moves old previews on their next deploy.
func (rt *Router) previewDomainHost(ctx context.Context, appName string, prNumber int, branch string) (host string, ok bool, err error) {
	domain := rt.previewDomainSetting(ctx)
	if domain == "" {
		return "", false, nil
	}
	self := previewAppName(appName, prNumber)
	if rt.previewEnvironments != nil {
		if row, gerr := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, prNumber); gerr == nil && row != nil && oneLabelUnder(strings.ToLower(row.Domain), domain) {
			return row.Domain, true, nil
		}
	}
	in := previewnames.Input{App: appName, Number: prNumber, Branch: branch, Style: previewnames.Style(rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomainNameStyle))}
	label, err := rt.assignPreviewLabel(ctx, in, domain, self)
	if err != nil {
		rt.logger.Error("api: preview domain: no host assigned", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", prNumber))
		return "", true, err
	}
	return previewnames.Host(label, domain), true, nil
}

// branchDomainHost is the preview domain host for a branch deploy. The host is stored on the
// branch deploy row after the first deploy and reused, so it is stable across pushes.
func (rt *Router) branchDomainHost(ctx context.Context, appName, slug, self string) (host string, ok bool, err error) {
	domain := rt.previewDomainSetting(ctx)
	if domain == "" {
		return "", false, nil
	}
	if rt.branchDeploys != nil {
		if row, gerr := rt.branchDeploys.GetBranchDeployBySlug(ctx, appName, slug); gerr == nil && row != nil && oneLabelUnder(strings.ToLower(row.Domain), domain) {
			return row.Domain, true, nil
		}
	}
	in := previewnames.Input{App: appName, Branch: slug, Style: previewnames.StyleBranchDeploy}
	label, err := rt.assignPreviewLabel(ctx, in, domain, self)
	if err != nil {
		rt.logger.Error("api: branch deploy: no preview host assigned", slog.String("error", err.Error()), slog.String("app_name", appName))
		return "", true, err
	}
	return previewnames.Host(label, domain), true, nil
}

// oneLabelUnder reports whether host is exactly one label below domain.
func oneLabelUnder(host, domain string) bool {
	return domain != "" && strings.HasSuffix(host, "."+domain) && strings.Count(host, ".") == strings.Count(domain, ".")+1
}
