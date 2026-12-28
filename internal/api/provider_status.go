package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/providerstatus"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// ProviderUsageStore tells which providers this install is connected to.
type ProviderUsageStore interface {
	ListGitSources(ctx context.Context) ([]store.GitSourceSummary, error)
	ListCloudflareAccounts(ctx context.Context) ([]store.CloudflareAccount, error)
	ListCloudConnections(ctx context.Context) ([]store.CloudConnection, error)
}

type providerStatusState struct {
	store   ProviderUsageStore
	checker *providerstatus.Checker
}

// WithProviderStatus enables provider outage notices.
func WithProviderStatus(s ProviderUsageStore, c *providerstatus.Checker) Option {
	// ref: b3e7420c54f6
	return func(rt *Router) { rt.providerStatus = &providerStatusState{store: s, checker: c} }
}

type providerStatusResource struct {
	Provider    string `json:"provider"`
	Indicator   string `json:"indicator"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Degraded    bool   `json:"degraded"`
}

type providerStatusListResource struct {
	Enabled   bool                     `json:"enabled"`
	Providers []providerStatusResource `json:"providers"`
}

func (rt *Router) registerProviderStatusRoutes(mux *http.ServeMux) {
	// Public status of the providers this install is connected to.
	mux.HandleFunc("GET /api/v1/provider-status", rt.requireAbility(AbilityRead, rt.handleProviderStatus))
}

func (rt *Router) connectedProviders(ctx context.Context) []string {
	var out []string
	warn := func(err error) {
		rt.logger.Warn("api: provider status: read connections failed", slog.String("error", err.Error()))
	}
	if sources, err := rt.providerStatus.store.ListGitSources(ctx); err != nil {
		warn(err)
	} else {
		for _, s := range sources {
			if strings.Contains(s.RepoURL, "github.com") {
				out = append(out, providerstatus.GitHub)
				break
			}
		}
	}
	if accounts, err := rt.providerStatus.store.ListCloudflareAccounts(ctx); err != nil {
		warn(err)
	} else if len(accounts) > 0 {
		out = append(out, providerstatus.Cloudflare)
	}
	if conns, err := rt.providerStatus.store.ListCloudConnections(ctx); err != nil {
		warn(err)
	} else {
		for _, c := range conns {
			out = append(out, c.Provider)
		}
	}
	return out
}

func (rt *Router) providerStatuses(ctx context.Context) (bool, []providerstatus.Status) {
	if rt.providerStatus == nil || rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyProviderStatusEnabled) {
		return false, nil
	}
	return true, rt.providerStatus.checker.Check(ctx, rt.connectedProviders(ctx))
}

func (rt *Router) handleProviderStatus(w http.ResponseWriter, r *http.Request) {
	enabled, list := rt.providerStatuses(r.Context())
	res := providerStatusListResource{Enabled: enabled, Providers: []providerStatusResource{}}
	for _, s := range list {
		res.Providers = append(res.Providers, providerStatusResource{Provider: s.Provider, Indicator: s.Indicator, Description: s.Description, URL: s.URL, Degraded: s.Degraded()})
	}
	writeJSON(w, http.StatusOK, res)
}

// providerOutageAttentionItems raises announced provider problems.
func (rt *Router) providerOutageAttentionItems(r *http.Request) []attention.Item {
	_, list := rt.providerStatuses(r.Context())
	var items []attention.Item
	for _, s := range list {
		if s.Degraded() {
			items = append(items, feedItem(attention.Warning, attention.KindProviderOutage, s.Provider, s.Description, map[string]string{"provider": s.Provider}))
		}
	}
	return items
}
