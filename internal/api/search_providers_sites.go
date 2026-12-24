package api

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store"
)

// searchPrefixStaticSite marks docs judged by the static site list's visibility rule.
const searchPrefixStaticSite = "searchsite:"

func (rt *Router) listSearchSites(ctx context.Context) ([]store.StaticSite, error) {
	// ref: 3b06807c6b1f
	if rt.staticSites == nil {
		return nil, nil
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list static sites: %w", err)
	}
	return sites, nil
}

func (rt *Router) staticSiteSearchDocs(ctx context.Context) ([]search.Doc, error) {
	sites, err := rt.listSearchSites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]search.Doc, 0, len(sites))
	for _, s := range sites {
		out = append(out, search.Doc{
			Ref: "static-site:" + s.Name, Kind: search.KindStaticSite, Title: s.Name,
			Body:   strings.TrimSpace("static site " + strings.Join(s.Domains, " ")),
			Prefix: searchPrefixStaticSite, Name: s.Name, Ability: AbilityRead, Href: "/pages/" + s.Name,
		})
	}
	return out, nil
}

func siteDomainDoc(domain, site string) search.Doc {
	return search.Doc{
		Ref: "domain:" + domain, Kind: search.KindDomain, Title: domain, Body: "serves static site " + site, App: site,
		Prefix: searchPrefixStaticSite, Name: site, Ability: AbilityRead, Href: "/pages/" + site,
	}
}

// staticSiteDomainDocs skips domains already listed, so none appears twice.
func staticSiteDomainDocs(sites []store.StaticSite, listed map[string]bool) []search.Doc {
	var out []search.Doc
	for _, s := range sites {
		for _, d := range s.Domains {
			if listed[d] {
				continue
			}
			listed[d] = true
			out = append(out, siteDomainDoc(d, s.Name))
		}
	}
	return out
}

// Only the task name is indexed: a command, URL or output can hold secrets.
func (rt *Router) scheduledTaskSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.scheduledTasks == nil {
		return nil, nil
	}
	apps, err := rt.searchAppNames(ctx)
	if err != nil {
		return nil, err
	}
	byApp, err := rt.tasksForServices(ctx, apps)
	if err != nil {
		return nil, fmt.Errorf("list scheduled tasks: %w", err)
	}
	var out []search.Doc
	for _, app := range apps {
		if store.IsCanaryService(app) {
			continue
		}
		for _, t := range byApp[app] {
			if t.Name == "" || strings.HasPrefix(t.Name, oneShotTaskNamePrefix) {
				continue
			}
			out = append(out, search.Doc{
				Ref: "scheduled-task:" + t.ID, Kind: search.KindScheduledTask, Title: t.Name, Body: "scheduled task on " + app, App: app,
				Prefix: resourcePrefixApp, Name: app, Ability: AbilityRead, Href: "/apps/" + app + "/scheduled-tasks",
			})
		}
	}
	return out, nil
}
