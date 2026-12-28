package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/search"
)

const (
	// searchPrefixMonitor marks uptime monitors, which have no app or team owner.
	searchPrefixMonitor = "searchmonitor:"
	// searchPrefixIncident carries an incident's app, or one of the markers below, in Name.
	searchPrefixIncident   = "searchincident:"
	searchIncidentManual   = "-manual"
	searchIncidentPlatform = "-platform"
)

var searchURLUserInfo = lazyre.New(`://[^/\s]*@`)

// searchSafeTitle drops user info from any URL an operator put in a name.
func searchSafeTitle(s string) string { return searchURLUserInfo.ReplaceAllString(s, "://") }

func (rt *Router) searchAppSet(ctx context.Context) (map[string]bool, error) {
	// ref: 4ca8c2d2c554
	names, err := rt.searchAppNames(ctx)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set, nil
}

// App pipelines only, by name: the YAML holds commands and is never indexed.
func (rt *Router) pipelineSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.pipelineStore == nil {
		return nil, nil
	}
	apps, err := rt.searchAppSet(ctx)
	if err != nil {
		return nil, err
	}
	pipes, err := rt.pipelineStore.ListPipelines(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list pipelines: %w", err)
	}
	var out []search.Doc
	for _, p := range pipes {
		if !apps[p.AppName] || p.Name == "" {
			continue
		}
		out = append(out, search.Doc{
			Ref: "pipeline:" + p.ID, Kind: search.KindPipeline, Title: searchSafeTitle(p.Name), Body: "pipeline on " + p.AppName, App: p.AppName,
			Prefix: resourcePrefixApp, Name: p.AppName, Ability: AbilityRead, Href: "/apps/" + p.AppName + "/pipelines/" + p.Name,
		})
	}
	return out, nil
}

// Name and kind only: a monitor's URL, host and headers can hold credentials.
func (rt *Router) monitorSearchDocs(ctx context.Context) ([]search.Doc, error) {
	svc := rt.monitorSvc()
	if svc == nil {
		return nil, nil
	}
	list, err := svc.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitors: %w", err)
	}
	out := make([]search.Doc, 0, len(list))
	for _, m := range list {
		if m.Name == "" {
			continue
		}
		out = append(out, search.Doc{
			Ref: "monitor:" + m.ID, Kind: search.KindMonitor, Title: searchSafeTitle(m.Name), Body: "uptime monitor " + m.Kind,
			Prefix: searchPrefixMonitor, Name: m.ID, Ability: AbilityRead, Href: "/status",
		})
	}
	return out, nil
}

type searchRuleLister interface {
	ListRules(ctx context.Context) ([]alerting.Rule, error)
}

func (rt *Router) searchRules(ctx context.Context) ([]alerting.Rule, error) {
	lister, ok := rt.alertRules.(searchRuleLister)
	if !ok {
		return nil, nil
	}
	rules, err := lister.ListRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	return rules, nil
}

// Only rules of one app: the rules route that shows them is per app.
func (rt *Router) alertRuleSearchDocs(ctx context.Context) ([]search.Doc, error) {
	rules, err := rt.searchRules(ctx)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	apps, err := rt.searchAppSet(ctx)
	if err != nil {
		return nil, err
	}
	var out []search.Doc
	for _, r := range rules {
		app := r.App()
		if !apps[app] || r.Name == "" {
			continue
		}
		out = append(out, search.Doc{
			Ref: "alert-rule:" + r.ID, Kind: search.KindAlertRule, Title: searchSafeTitle(r.Name), Body: "alert rule on " + app, App: app,
			Prefix: resourcePrefixApp, Name: app, Ability: AbilityRead, Href: "/apps/" + app + "/alerts",
		})
	}
	return out, nil
}

// Title only: incident notes and drafts are never indexed.
func (rt *Router) incidentSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.incidents == nil {
		return nil, nil
	}
	list, err := rt.incidents.ListInternalStatusIncidents(ctx, incidentListLimit)
	if err != nil {
		return nil, fmt.Errorf("list incidents: %w", err)
	}
	rules, err := rt.searchRules(ctx)
	if err != nil {
		return nil, err
	}
	ruleApps := make(map[string]string, len(rules))
	for _, r := range rules {
		ruleApps[r.ID] = r.App()
	}
	out := make([]search.Doc, 0, len(list))
	for _, i := range list {
		if i.Title == "" {
			continue
		}
		name, app := searchIncidentManual, ""
		if i.Source == incidentSourceAlert {
			ruleID, refApp, auto := incident.ParseAlertRef(i.SourceRef)
			if found, ok := ruleApps[ruleID]; ok && !auto {
				refApp = found
			}
			name, app = searchIncidentPlatform, refApp
			if app != "" {
				name = app
			}
		}
		out = append(out, search.Doc{
			Ref: "incident:" + i.ID, Kind: search.KindIncident, Title: searchSafeTitle(i.Title), Body: "incident " + i.InternalState, App: app,
			UpdatedAt: i.UpdatedAt, Prefix: searchPrefixIncident, Name: name, Ability: AbilityReadSensitive, Href: "/incidents?id=" + i.ID,
		})
	}
	return out, nil
}
