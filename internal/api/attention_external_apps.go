package api

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/attention"
)

// isInstanceAdmin is true for a root caller at instance level, never for an agent token.
// Items naming servers, containers or apps of every team need it: a team scoped root token is not enough.
func (rt *Router) isInstanceAdmin(r *http.Request, abilities []string) bool {
	if !hasAbility(abilities, AbilityRoot) || !callerIsInstance(r) || rt.callerIsAgent(r) {
		return false
	}
	_, restricted := rt.restrictedAgent(r)
	return !restricted
}

// externalAppAttentionItems raises one item per external app that is not fully
// up. Only an instance admin may learn what else runs on this server.
func (rt *Router) externalAppAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 62863c278fe4
	if rt.externalApps == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	apps, err := rt.externalApps.ListExternalApps(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list external apps failed", slog.String("error", err.Error()))
		return nil
	}
	if len(apps) == 0 {
		return nil
	}
	runtime, ok := rt.localDockerRuntime()
	if !ok {
		return nil
	}
	all, err := runtime.ListByPrefix(ctx, "")
	if err != nil {
		rt.logger.Warn("api: attention feed: list containers failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, a := range apps {
		status := toExternalApp(a, all).Status
		var state string
		switch status {
		case externalStopped:
			state = "is stopped"
		case externalPartial:
			state = "is only partly running"
		case externalMissing:
			state = "has no containers left"
		default:
			continue
		}
		it := feedItem(attention.Warning, attention.KindExternalAppDown, a.Name,
			"External app "+a.Name+" "+state+".", map[string]string{"app": a.Name, "status": status})
		it.Title = "External app " + a.Name + " " + state
		it.Action = "Open the app to see its containers and logs."
		it.Link = "/external-apps/" + url.PathEscape(a.Name)
		items = append(items, it)
	}
	return items
}
