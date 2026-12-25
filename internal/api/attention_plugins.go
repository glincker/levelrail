package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/experimental"
)

// mayReadPluginDetail is true for a person who may see the Plugins page, never an agent token.
func (rt *Router) mayReadPluginDetail(r *http.Request) bool {
	// ref: fc645b62015d
	agent, err := rt.callerAgentToken(r)
	return err == nil && agent == nil && !rt.callerIsAgent(r)
}

// pluginAttentionItems lists broken plugins, failing sources and updates from stored state, without any fetch.
func (rt *Router) pluginAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.plugins == nil || !featureOn(experimental.Plugins) || !hasAbility(abilities, AbilityRoot) || !rt.mayReadPluginDetail(r) {
		return nil
	}
	// The Plugins page is instance wide, so a team scoped admin must not see it here either.
	if scope, ok := callerTeamScope(r.Context()); !ok || (scope != nil && !scope.instance) {
		return nil
	}
	problems, err := rt.plugins.Problems(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: plugin problems failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, p := range problems {
		params := map[string]string{"name": p.Plugin}
		if p.UntrustedKey {
			items = append(items, feedItem(attention.Warning, attention.KindPluginKeyUntrusted, p.Plugin, "its signing key is not on the trust list, so it does not run", params))
			continue
		}
		items = append(items, feedItem(attention.Warning, attention.KindPluginDown, p.Plugin, "it is enabled but not running because its last check failed", params))
	}
	if rt.marketplace == nil {
		return items
	}
	failing, updates, err := rt.marketplace.StoredProblems(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: plugin sources failed", slog.String("error", err.Error()))
		return items
	}
	for _, s := range failing {
		severity, detail := attention.Warning, "its index could not be fetched or verified the last time it was checked"
		params := map[string]string{"name": s.Name, "source_id": s.ID, "reason": s.ErrorKind}
		if !s.SavedAt.IsZero() {
			detail = "its index could not be fetched, using the saved copy from " + s.SavedAt.UTC().Format("2006-01-02 15:04 UTC")
			params["saved_at"] = s.SavedAt.UTC().Format(time.RFC3339)
			if !s.Outdated {
				severity = attention.Info
			}
		}
		it := feedItem(severity, attention.KindPluginSourceFailing, s.Name, detail, params)
		it.ID = attention.KindPluginSourceFailing + ":" + s.ID
		items = append(items, it)
	}
	if len(updates) > 0 {
		items = append(items, feedItem(attention.Info, attention.KindPluginUpdates, "plugins", "a newer signed version is listed for "+strings.Join(updates, ", "), map[string]string{"count": strconv.Itoa(len(updates)), "names": strings.Join(updates, ", ")}))
	}
	return items
}
