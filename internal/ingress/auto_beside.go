package ingress

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/spendcap"
	"github.com/glincker/levelrail/internal/store"
)

// AutoBesideRules decides whether an app with its own domain may also answer on
// its automatic address, which carries none of the domain's access rules.
type AutoBesideRules struct {
	domains map[string]bool
	apps    map[string]bool
	// previews maps the app id of a preview or branch deploy to the app it was made from.
	previews map[string]string
}

// ServesBeside reports whether svc also answers on its automatic address next to hosts, the domains it
// routes now. previewGated marks a preview that needs its sign-in first. The ingress and the API share it.
func (r AutoBesideRules) ServesBeside(svc store.DesiredService, hosts []string, settings store.IngressSettings, previewGated bool) bool {
	// ref: f11c591c9160
	return len(hosts) > 0 && !settings.FallbackDomainsDisabled && ServesHTTP(svc) && !previewGated &&
		!store.IsCanaryService(svc.Name) && r.allows(svc, append(slices.Clone(svc.Domains), hosts...))
}

// allows is false when svc, the app it previews, or any of its domains has a rule a second address would bypass.
func (r AutoBesideRules) allows(svc store.DesiredService, domains []string) bool {
	if r.apps[svc.Name] {
		return false
	}
	for _, id := range []string{svc.Name, svc.AppID} {
		if id == "" {
			continue
		}
		// A fanned out service follows the parent's service of the same suffix too.
		if parent, ok := r.previews[id]; ok && (r.apps[parent] || r.apps[parent+strings.TrimPrefix(svc.Name, id)]) {
			return false
		}
	}
	for _, d := range domains {
		if r.domains[strings.ToLower(d)] {
			return false
		}
	}
	return true
}

func (r AutoBesideRules) protect(domain string) { r.domains[strings.ToLower(domain)] = true }

// LoadAutoBesideRules reads every access rule src can list. A failed read is an
// error, so callers withhold the address instead of opening it.
func LoadAutoBesideRules(ctx context.Context, src any, now time.Time) (AutoBesideRules, error) {
	r := AutoBesideRules{domains: map[string]bool{}, apps: map[string]bool{}, previews: map[string]string{}}
	loaders := []func() error{
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainBasicAuth(context.Context) ([]store.DomainBasicAuth, error)
			}) ([]store.DomainBasicAuth, error) {
				return s.ListDomainBasicAuth(ctx)
			}, func(x store.DomainBasicAuth) string { return x.Domain })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainWAF(context.Context) ([]store.DomainWAF, error)
			}) ([]store.DomainWAF, error) {
				return s.ListDomainWAF(ctx)
			}, func(x store.DomainWAF) string { return x.Domain })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainClientCerts(context.Context) ([]store.DomainClientCert, error)
			}) ([]store.DomainClientCert, error) {
				return s.ListDomainClientCerts(ctx)
			}, func(x store.DomainClientCert) string { return x.Domain })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainMaintenance(context.Context) ([]string, error)
			}) ([]string, error) {
				return s.ListDomainMaintenance(ctx)
			}, func(x string) string { return x })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainRedirects(context.Context) ([]store.DomainRedirect, error)
			}) ([]store.DomainRedirect, error) {
				return s.ListDomainRedirects(ctx)
			}, func(x store.DomainRedirect) string { return x.Domain })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainTrafficPolicies(context.Context) ([]store.DomainTrafficPolicy, error)
			}) ([]store.DomainTrafficPolicy, error) {
				return s.ListDomainTrafficPolicies(ctx)
			}, func(x store.DomainTrafficPolicy) string { return x.Domain })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainAuthGates(context.Context) ([]store.DomainAuthGate, error)
			}) ([]store.DomainAuthGate, error) {
				return s.ListDomainAuthGates(ctx)
			}, func(x store.DomainAuthGate) string {
				if !x.Enabled {
					return ""
				}
				return x.Domain
			})
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainKeyGates(context.Context) ([]store.DomainKeyGate, error)
			}) ([]store.DomainKeyGate, error) {
				return s.ListDomainKeyGates(ctx)
			}, func(x store.DomainKeyGate) string {
				if !x.Enabled {
					return ""
				}
				return x.Domain
			})
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ActiveHubProtectedHosts(context.Context) ([]string, error)
			}) ([]string, error) {
				return s.ActiveHubProtectedHosts(ctx)
			}, func(x string) string { return x })
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListEdgeFirewallRules(context.Context) ([]store.EdgeFirewallRule, error)
			}) ([]store.EdgeFirewallRule, error) {
				return s.ListEdgeFirewallRules(ctx)
			}, func(x store.EdgeFirewallRule) string {
				// Global rules cover every host, and app scoped ones follow the automatic address.
				if !x.Enabled || x.DryRun {
					return ""
				}
				return x.Scope
			})
		},
		func() error {
			return protectRows(r, src, func(s interface {
				ListDomainReach(context.Context) ([]store.DomainReach, error)
			}) ([]store.DomainReach, error) {
				return s.ListDomainReach(ctx)
			}, func(x store.DomainReach) string {
				mode := domainreach.Mode(x.Override)
				if !domainreach.Settable(mode) {
					mode = domainreach.Mode(x.Detected)
				}
				if !domainreach.Private(mode) {
					return ""
				}
				return x.Domain
			})
		},
		func() error {
			s, ok := src.(AutoHostOptOutSource)
			if !ok {
				return nil
			}
			off, err := s.ListAppAutoHostOptOuts(ctx)
			maps.Copy(r.apps, off)
			return err
		},
		func() error {
			s, ok := src.(interface {
				ListAppAutoHostBesideOff(context.Context) (map[string]bool, error)
			})
			if !ok {
				return nil
			}
			off, err := s.ListAppAutoHostBesideOff(ctx)
			maps.Copy(r.apps, off)
			return err
		},
		func() error {
			s, ok := src.(interface {
				ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error)
			})
			if !ok {
				return nil
			}
			rows, err := s.ListPreviewEnvironments(ctx)
			for _, p := range rows {
				r.previews[p.PreviewAppID] = p.AppName
			}
			return err
		},
		func() error {
			s, ok := src.(interface {
				ListBranchDeploys(context.Context) ([]store.BranchDeploy, error)
			})
			if !ok {
				return nil
			}
			rows, err := s.ListBranchDeploys(ctx)
			for _, b := range rows {
				r.previews[b.DeployAppID] = b.AppName
			}
			return err
		},
		func() error {
			s, ok := src.(interface {
				ListLoginGatedApps(context.Context) (map[string]store.AppLoginGate, error)
			})
			if !ok {
				return nil
			}
			gated, err := s.ListLoginGatedApps(ctx)
			for app := range gated {
				r.apps[app] = true
			}
			return err
		},
		func() error {
			s, ok := src.(interface {
				ListSpendCapEnforcements(context.Context, string) ([]spendcap.Enforcement, error)
			})
			if !ok {
				return nil
			}
			capped, err := s.ListSpendCapEnforcements(ctx, spendcap.Period(now))
			for _, e := range capped {
				r.apps[e.App] = true
			}
			return err
		},
	}
	for _, load := range loaders {
		if err := load(); err != nil {
			return AutoBesideRules{}, fmt.Errorf("automatic address rules: %w", err)
		}
	}
	return r, nil
}

// protectRows protects the domain of every row, when src can list them.
func protectRows[S any, T any](r AutoBesideRules, src any, list func(S) ([]T, error), domain func(T) string) error {
	s, ok := src.(S)
	if !ok {
		return nil
	}
	rows, err := list(s)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if d := domain(row); d != "" {
			r.protect(d)
		}
	}
	return nil
}
