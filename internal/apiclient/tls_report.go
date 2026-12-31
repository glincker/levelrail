package apiclient

import (
	"context"

	"github.com/glincker/levelrail/internal/tlsreport"
)

// DomainTLSReport is GET /api/v1/domains/tls-report's body.
type DomainTLSReport struct {
	Domains   []tlsreport.Row `json:"domains"`
	PolicyMin string          `json:"policy_min"`
	Skipped   int             `json:"skipped"`
}

// DomainTLSReport calls GET /api/v1/domains/tls-report.
func (c *Client) DomainTLSReport(ctx context.Context) (DomainTLSReport, error) {
	return getJSON[DomainTLSReport](ctx, c, "/api/v1/domains/tls-report")
}
