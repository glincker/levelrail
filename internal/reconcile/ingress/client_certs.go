package ingress

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/ingress"
)

// clientCertHosts maps each protected domain to its CAs. A bundle that no
// longer parses keeps an empty list, which refuses the domain.
func (c *Controller) clientCertHosts(ctx context.Context) (map[string][]string, error) {
	// ref: 12d5c4e46b6f
	rows, err := c.store.ListDomainClientCerts(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(rows))
	for _, row := range rows {
		ca, err := ingress.ParseClientCA(row.CAPEM)
		if err != nil {
			c.logger.Error("ingress: client CA cannot be read, refusing the domain", slog.String("domain", row.Domain), slog.String("error", err.Error()))
		}
		out[row.Domain] = ca.DER
	}
	return out, nil
}
