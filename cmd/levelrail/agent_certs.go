package main

import (
	"os"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
)

// agentCertServerOptions reads the agent certificate and security event env vars (ADR 021).
func agentCertServerOptions(db agent.SecurityStore) []agent.Option {
	return []agent.Option{
		agent.WithSecurityLog(db, agent.SecurityConfig{
			CoalesceWindow: envDuration("APP_NODE_SECURITY_COALESCE_WINDOW", agent.DefaultSecurityCoalesceWindow),
			PerNodeCap:     envInt("APP_NODE_SECURITY_EVENTS_PER_NODE", agent.DefaultSecurityPerNodeCap),
			Retention:      envDuration("APP_NODE_SECURITY_EVENT_RETENTION", agent.DefaultSecurityRetention),
		}),
		agent.WithCertValidity(envDuration("APP_AGENT_CERT_VALIDITY", agent.DefaultClientCertValidity)),
		agent.WithRenewGrace(envDuration("APP_AGENT_CERT_RENEW_GRACE", agent.DefaultCertRenewGrace)),
	}
}

// nodeCertThresholds reads APP_NODE_CERT_EXPIRY_WARNING and
// APP_NODE_CERT_EXPIRY_CRITICAL, shared by the node API and the
// node_cert_expiring alert so both agree.
func nodeCertThresholds() (warning, critical time.Duration) {
	return envDuration("APP_NODE_CERT_EXPIRY_WARNING", alerting.DefaultNodeCertWarning),
		envDuration("APP_NODE_CERT_EXPIRY_CRITICAL", alerting.DefaultNodeCertCritical)
}

// configureNodeCerts applies the node certificate and agent version
// settings to the API router. APP_AGENT_MIN_VERSION empty disables the
// outdated-agent check.
func configureNodeCerts(rt *api.Router, sessions api.NodeSessionCloser, trust api.NodeTrustControl, relay api.K8sRelayOpener) {
	warning, critical := nodeCertThresholds()
	for _, opt := range []api.Option{
		api.WithNodeCertThresholds(warning, critical),
		api.WithMinAgentVersion(os.Getenv("APP_AGENT_MIN_VERSION")),
		api.WithNodeSessionCloser(sessions),
		api.WithNodeTrustControl(trust),
		api.WithK8sRelay(relay),
		api.WithNodeCertDrillTimeout(envDuration("APP_NODE_CERT_DRILL_TIMEOUT", api.DefaultCertDrillTimeout)),
	} {
		opt(rt)
	}
}
