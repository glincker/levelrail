package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// databaseVisibilityFilter reports whether the caller can read a database.
func (rt *Router) databaseVisibilityFilter(r *http.Request) (func(name string) bool, error) {
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return nil, err
	}
	return func(name string) bool {
		return scope.authorize(abilities, policies, AbilityRead, resourcePrefixDatabase, name)
	}, nil
}

// backupVisible hides a backup only when it belongs to an app or database
// the caller cannot read.
func backupVisible(h store.BackupHistory, canSeeApp, canSeeDB func(string) bool) bool {
	if h.ServiceName != "" && !canSeeApp(h.ServiceName) {
		return false
	}
	return h.DatabaseName == "" || canSeeDB(h.DatabaseName)
}

// domainOwners maps each domain to the apps that serve it.
func (rt *Router) domainOwners(ctx context.Context) (map[string][]string, error) {
	owners := map[string][]string{}
	key := strings.ToLower
	domains, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service domains: %w", err)
	}
	for _, d := range domains {
		owners[key(d.Domain)] = append(owners[key(d.Domain)], d.ServiceName)
	}
	services, err := rt.routeHeads(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list static sites: %w", err)
	}
	for _, s := range sites {
		for _, d := range s.Domains {
			owners[key(d)] = append(owners[key(d)], s.Name)
		}
	}
	// A host someone chose is never served under an automatic name.
	configured, err := rt.otherConfiguredHosts(ctx, services)
	if err != nil {
		return nil, err
	}
	for d := range owners {
		configured[d] = true
	}
	for _, res := range rt.servedResolvers(ctx) {
		for _, svc := range services {
			if d, ok := res.Domain(svc.Name); ok && !configured[key(d)] && !slices.Contains(owners[key(d)], svc.Name) {
				owners[key(d)] = append(owners[key(d)], svc.Name)
			}
		}
	}
	return owners, nil
}

type routeHeadStore interface {
	ListServiceRouteHeads(ctx context.Context) ([]store.DesiredService, error)
}

// routeHeads lists services with only name, environment and domains when the store can.
func (rt *Router) routeHeads(ctx context.Context) ([]store.DesiredService, error) {
	if s, ok := rt.apps.(routeHeadStore); ok {
		return s.ListServiceRouteHeads(ctx)
	}
	return rt.apps.ListDesiredServices(ctx)
}

type allEnvironmentDomainStore interface {
	ListAllServiceEnvironmentDomains(ctx context.Context) (map[string]map[string][]string, error)
}

// otherConfiguredHosts is the set of routed hosts outside the app and site domain lists: standalone
// domains and the domains of each app's active environment.
func (rt *Router) otherConfiguredHosts(ctx context.Context, services []store.DesiredService) (map[string]bool, error) {
	out := map[string]bool{}
	if st := rt.standaloneStore(); st != nil {
		rows, err := st.ListStandaloneDomains(ctx)
		if err != nil {
			return nil, fmt.Errorf("list standalone domains: %w", err)
		}
		for _, d := range rows {
			out[strings.ToLower(d.Domain)] = true
		}
	}
	if st, ok := rt.apps.(allEnvironmentDomainStore); ok {
		sets, err := st.ListAllServiceEnvironmentDomains(ctx)
		if err != nil {
			return nil, fmt.Errorf("list environment domains: %w", err)
		}
		for _, svc := range services {
			for _, d := range store.EffectiveServiceDomains(svc.Domains, svc.EnvironmentID, sets[svc.Name]) {
				out[strings.ToLower(d)] = true
			}
		}
	}
	return out, nil
}

// pageBackups fills up to limit visible backups. It re-reads the same cursor
// with a doubled window until the page is full or history is exhausted, so
// hidden rows never truncate a page and same-second rows never straddle a
// batch boundary.
func (rt *Router) pageBackups(ctx context.Context, limit int, before *time.Time, canSeeApp, canSeeDB func(string) bool) ([]store.BackupHistory, error) {
	for window := limit; ; window *= 2 {
		rows, err := rt.backupHistory.ListAllBackupHistory(ctx, window, before)
		if err != nil {
			return nil, fmt.Errorf("list backup history: %w", err)
		}
		var out []store.BackupHistory
		for _, h := range rows {
			if backupVisible(h, canSeeApp, canSeeDB) {
				out = append(out, h)
				if len(out) == limit {
					return out, nil
				}
			}
		}
		if len(rows) < window {
			return out, nil
		}
	}
}

// certVisible hides a certificate only when its domain or a SAN belongs to
// an app the caller cannot read; certificates matching no app stay visible.
func certVisible(domain string, sans []string, owners map[string][]string, canSee func(string) bool) bool {
	for _, d := range append([]string{domain}, sans...) {
		for _, app := range owners[strings.ToLower(d)] {
			if !canSee(app) {
				return false
			}
		}
	}
	return true
}
