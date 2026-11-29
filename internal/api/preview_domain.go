package api

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/previewnames"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// previewDomainSetting is the configured preview domain, empty when the feature is off.
func (rt *Router) previewDomainSetting(ctx context.Context) string {
	if rt.runtimeSettings == nil {
		return ""
	}
	return strings.Trim(strings.ToLower(strings.TrimSpace(rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomain))), ".")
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
// self is the service name that is allowed to keep its own host.
func (rt *Router) previewHostTaken(ctx context.Context, host, self string) bool {
	if rt.domains != nil {
		owner, err := rt.primaryDomainOwner(ctx, host)
		if err != nil || (owner != "" && owner != self) {
			return true
		}
	}
	if rt.previewEnvironments != nil {
		all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
		if err != nil {
			return true
		}
		for _, p := range all {
			if strings.EqualFold(p.Domain, host) && p.PreviewAppID != self && previewAppName(p.AppName, p.PRNumber) != self {
				return true
			}
		}
	}
	return false
}

// previewDomainHost returns the host under the preview domain for one pull request. ok is false
// when the feature is off or no name could be assigned, so the caller keeps its current order.
// The stored row host is reused so a name never changes between pushes.
func (rt *Router) previewDomainHost(ctx context.Context, appName string, prNumber int, branch string) (host string, ok bool) {
	domain := rt.previewDomainSetting(ctx)
	if domain == "" {
		return "", false
	}
	self := previewAppName(appName, prNumber)
	if rt.previewEnvironments != nil {
		if row, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, prNumber); err == nil && row != nil && row.Domain != "" {
			return row.Domain, true
		}
	}
	in := previewnames.Input{App: appName, Number: prNumber, Branch: branch, Style: previewnames.Style(rt.runtimeSettings.String(ctx, runtimesettings.KeyPreviewsDomainNameStyle))}
	label, err := previewnames.Assign(in, rt.previewNamePolicy(ctx), func(l string) bool {
		return rt.previewHostTaken(ctx, previewnames.Host(l, domain), self)
	})
	if err != nil {
		rt.logger.Error("api: preview domain: no free name", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", prNumber))
		return "", false
	}
	return previewnames.Host(label, domain), true
}

// branchDomainHost is the preview domain host for a branch deploy. The name is deterministic
// and the deploy's own service may keep its host, so repeated pushes get the same name.
func (rt *Router) branchDomainHost(ctx context.Context, appName, slug, self string) (host string, ok bool) {
	domain := rt.previewDomainSetting(ctx)
	if domain == "" {
		return "", false
	}
	in := previewnames.Input{App: appName, Branch: slug, Style: previewnames.StyleBranch}
	label, err := previewnames.Assign(in, rt.previewNamePolicy(ctx), func(l string) bool {
		return rt.previewHostTaken(ctx, previewnames.Host(l, domain), self)
	})
	if err != nil {
		rt.logger.Error("api: branch deploy: no free preview name", slog.String("error", err.Error()), slog.String("app_name", appName))
		return "", false
	}
	return previewnames.Host(label, domain), true
}

// oneLabelUnder reports whether host is exactly one label below domain.
func oneLabelUnder(host, domain string) bool {
	return domain != "" && strings.HasSuffix(host, "."+domain) && strings.Count(host, ".") == strings.Count(domain, ".")+1
}
