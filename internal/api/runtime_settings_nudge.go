package api

import (
	"context"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// renderedSettings are read when the ingress config is rendered, so a change needs a reconcile to reach Caddy.
var renderedSettings = map[string]bool{runtimesettings.KeyIngressTrustedProxies: true, runtimesettings.KeyIngressGeoIPDatabase: true, runtimesettings.KeyIngressBotAgents: true, runtimesettings.KeyIngressMaxBodyBytes: true, runtimesettings.KeyIngressTrustedProxyPreset: true, runtimesettings.KeyIngressFallbackCerts: true, runtimesettings.KeyIngressIssueForWildcardDNSHosts: true, runtimesettings.KeyIngressUnmatchedMode: true, runtimesettings.KeyIngressTLSMinVersion: true, runtimesettings.KeyIngressTLSCipherProfile: true, runtimesettings.KeyIngressUnmatchedRedirectURL: true, runtimesettings.KeyIngressStableSleepRoutes: true, runtimesettings.KeyIngressInternalSuffixes: true}

func (rt *Router) nudgeIfRenderedSetting(key string) {
	if renderedSettings[key] {
		PublishEdgeSettings(context.Background(), rt.runtimeSettings)
		rt.nudgeReconciler()
	}
}

// internalSuffixes is the live ingress.internal_suffixes list.
func (rt *Router) internalSuffixes(ctx context.Context) []string {
	return rt.runtimeSettings.List(ctx, runtimesettings.KeyIngressInternalSuffixes)
}
