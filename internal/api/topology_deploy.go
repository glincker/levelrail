package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/store"
)

// successfulDeploySource is the optional batch read of each service's newest
// succeeded deploy, one query instead of a list per app.
type successfulDeploySource interface {
	LatestSuccessfulDeploys(ctx context.Context, services []string) (map[string]time.Time, error)
}

// topologyDeploys loads successful deploy times once; nil means unknown, so
// no deployed fact is invented.
func (rt *Router) topologyDeploys(r *http.Request, services []store.DesiredService) map[string]time.Time {
	// ref: 4446757d4f03
	src, ok := rt.deployAttempts.(successfulDeploySource)
	if !ok {
		return nil
	}
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = s.Name
	}
	m, err := src.LatestSuccessfulDeploys(r.Context(), names)
	if err != nil {
		rt.logger.Warn("api: topology: deploy state unavailable", slog.String("error", err.Error()))
		return nil
	}
	if m == nil {
		m = map[string]time.Time{}
	}
	return m
}

// applyAppDeployFacts adds deploy state and desired replicas to app nodes,
// reading only services already filtered to what the caller can see.
func applyAppDeployFacts(g *topologyGraph, services []store.DesiredService, deploys map[string]time.Time) {
	byName := make(map[string]store.DesiredService, len(services))
	for _, s := range services {
		byName[s.Name] = s
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		s, ok := byName[n.Label]
		if n.Kind != TopologyKindApp || !ok {
			continue
		}
		f := topologyFacts{}
		if n.Facts != nil {
			f = *n.Facts
		}
		if s.Replicas > 0 {
			r := s.Replicas
			f.ReplicasDesired = &r
		}
		if deploys != nil {
			at, done := deploys[s.Name]
			f.Deployed = &done
			if done {
				f.LastDeployAt = &at
			}
		}
		if f != (topologyFacts{}) {
			n.Facts = &f
		}
	}
}

// certIssuerFact names the CA only when it is a public one, never the raw
// issuer string of an internal or uploaded certificate.
func certIssuerFact(k certflow.Kind) string {
	switch k {
	case certflow.KindLetsEncrypt:
		return "Let's Encrypt"
	case certflow.KindStaging:
		return "Let's Encrypt (staging)"
	}
	return ""
}

// certWildcard reports whether any name on the certificate is a wildcard.
func certWildcard(c certificateStatus) bool {
	for _, n := range append([]string{c.Domain}, c.SANs...) {
		if strings.HasPrefix(n, "*.") {
			return true
		}
	}
	return false
}

// wildcardHost is the "*.parent" form a host would be covered by.
func wildcardHost(host string) string {
	if i := strings.Index(host, "."); i > 0 {
		return "*" + host[i:]
	}
	return ""
}
