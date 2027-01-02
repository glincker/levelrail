package ingress

import "github.com/glincker/levelrail/internal/trafficpolicy"

// EdgeSources is the saved state the route handlers read outside the Caddy config.
// The snapshot carries it so restored routes enforce the same rules.
type EdgeSources struct {
	GeoDatabase      string `json:"geo_database,omitempty"`
	GeoDatabaseSaved bool   `json:"geo_database_saved,omitempty"`
	// TrustedProxies is null for the environment list and empty for trusting nobody.
	TrustedProxies []string `json:"trusted_proxies"`
	BotAgents      []string `json:"bot_agents"`
}

func currentEdgeSources() *EdgeSources {
	e := &EdgeSources{TrustedProxies: publishedTrustedProxies(), BotAgents: trafficpolicy.PublishedBotAgents()}
	e.GeoDatabase, e.GeoDatabaseSaved = geoDatabaseInUse()
	return e
}

func (e *EdgeSources) publish() {
	if e == nil {
		return
	}
	PublishTrustedProxies(e.TrustedProxies)
	UseGeoDatabase(e.GeoDatabase, e.GeoDatabaseSaved)
	trafficpolicy.PublishBotAgents(e.BotAgents)
}
