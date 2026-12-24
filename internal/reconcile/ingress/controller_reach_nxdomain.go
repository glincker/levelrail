package ingress

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/ingress"
)

// nxdomainHTTP01 is the CA's wording for a missing address record; DNS-01 reports TXT instead.
const nxdomainHTTP01 = "NXDOMAIN looking up A"

// lookupHost is replaced by tests.
var lookupHost = net.DefaultResolver.LookupHost

// holdMissingNames stops public certificate orders for hosts the CA reported as
// NXDOMAIN while they still do not exist; each pass looks again.
func (c *Controller) holdMissingNames(ctx context.Context, claimed map[string]string, internal []string) []string {
	// ref: 72270c5112d1
	var missing []string
	for host := range claimed {
		if ingress.IsWildcardDomain(host) || slices.Contains(internal, host) {
			continue
		}
		f, failed := ingress.DefaultACMEFailures().Get(host)
		if !failed || !strings.Contains(f.Error, nxdomainHTTP01) {
			continue
		}
		var dnsErr *net.DNSError
		if _, err := lookupHost(ctx, host); errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			missing = append(missing, host)
		}
	}
	if len(missing) == 0 {
		return internal
	}
	public, known := c.publicCertHosts(ctx, true)
	for _, host := range missing {
		if known && !public[strings.ToLower(host)] {
			c.logger.InfoContext(ctx, "ingress: name does not exist, no certificate order", slog.String("domain", host))
			internal = append(internal, host)
		}
	}
	return internal
}
