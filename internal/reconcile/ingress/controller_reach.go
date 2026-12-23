package ingress

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/certfallback"
	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

type reachStore interface {
	ListDomainReach(ctx context.Context) ([]store.DomainReach, error)
	SaveDetectedReach(ctx context.Context, domain, mode, reason string) error
}

// applyReach adds tunnel and tailnet hosts to the internal-issuer list, so no public CA
// order is placed for them, and releases hosts overridden to direct or dns01.
func (c *Controller) applyReach(ctx context.Context, claimed map[string]string, internal []string) []string {
	// ref: 1886c3b57ca7
	st, ok := c.store.(reachStore)
	if !ok {
		return internal
	}
	list, err := st.ListDomainReach(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: list domain reach", slog.String("error", err.Error()))
		return internal
	}
	rows := make(map[string]store.DomainReach, len(list))
	for _, r := range list {
		rows[strings.ToLower(r.Domain)] = r
	}
	var routed []string
	if c.tunnelRoutes != nil {
		routed = c.tunnelRoutes(ctx)
	}
	// Published hosts are our own connector's routes, known before its log shows them.
	routed = append(routed, internal...)
	tailnetHosts := c.tailnetHosts(ctx, claimed, rows)
	public, known := c.publicCertHosts(ctx, len(routed) > 0 || len(tailnetHosts) > 0)

	for host := range claimed {
		key := strings.ToLower(host)
		row := rows[key]
		previous := domainreach.Mode(row.Detected)
		facts := domainreach.Facts{
			Previous: previous, ConnectorRouted: domainreach.Covers(routed, key),
			// Unknown certificate state counts as present, so nothing valid is replaced.
			PublicCert: !known || public[key],
		}
		// A certificate that already works, such as one from DNS-01, stays.
		facts.TailnetAddress = tailnet.IsName(key) || (tailnetHosts[key] && !facts.PublicCert)
		detected := domainreach.Detect(facts)
		if (domainreach.Private(detected.Mode) || previous == domainreach.Tailnet) && previous != detected.Mode {
			if err := st.SaveDetectedReach(ctx, key, string(detected.Mode), detected.Reason); err != nil {
				c.logger.WarnContext(ctx, "ingress: save detected reach", slog.String("domain", key), slog.String("error", err.Error()))
			}
		}
		facts.Override = domainreach.Mode(row.Override)
		effective := domainreach.Detect(facts)
		same := func(h string) bool { return strings.EqualFold(h, host) }
		switch {
		case domainreach.Private(effective.Mode) && !slices.ContainsFunc(internal, same):
			internal = append(internal, host)
		case effective.Source == domainreach.SourceOverride && !domainreach.Private(effective.Mode):
			internal = slices.DeleteFunc(internal, same)
		}
	}
	return c.holdMissingNames(ctx, claimed, internal)
}

// publicCertHosts reports which hosts hold a public certificate; known is false when that cannot be read.
func (c *Controller) publicCertHosts(ctx context.Context, needed bool) (hosts map[string]bool, known bool) {
	st, ok := c.certStore.(certfallback.Store)
	if !needed || !ok {
		return nil, !needed || c.certStore == nil
	}
	hosts, err := certfallback.PublicHosts(ctx, st)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: read stored certificates", slog.String("error", err.Error()))
		return nil, false
	}
	return hosts, true
}
