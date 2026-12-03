package api

import "github.com/glincker/levelrail/internal/runtimesettings"

// renderedSettings are read when the ingress config is rendered, so a change needs a reconcile to reach Caddy.
var renderedSettings = map[string]bool{runtimesettings.KeyIngressMaxBodyBytes: true, runtimesettings.KeyIngressTrustedProxyPreset: true, runtimesettings.KeyIngressFallbackCerts: true, runtimesettings.KeyIngressIssueForWildcardDNSHosts: true, runtimesettings.KeyIngressUnmatchedMode: true, runtimesettings.KeyIngressUnmatchedRedirectURL: true,
	runtimesettings.KeyIngressIPHosting: true, runtimesettings.KeyIngressIPCertProfile: true, runtimesettings.KeyIngressIPLANAddresses: true, runtimesettings.KeyIngressIPRenewAlertHours: true,
	runtimesettings.KeyIngressDefaultApp: true}

func (rt *Router) nudgeIfRenderedSetting(key string) {
	if renderedSettings[key] {
		rt.nudgeReconciler()
	}
}
