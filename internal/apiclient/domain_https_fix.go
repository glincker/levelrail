package apiclient

import (
	"context"
	"time"
)

// HTTPSFix mirrors internal/api's httpsFix.
type HTTPSFix struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	CLI    string `json:"cli,omitempty"`
	API    string `json:"api,omitempty"`
	Record string `json:"record,omitempty"`
}

// HTTPSFinding mirrors internal/api's httpsFinding.
type HTTPSFinding struct {
	ID       string    `json:"id"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	Fix      *HTTPSFix `json:"fix,omitempty"`
}

// HTTPSCheck mirrors internal/api's httpsCheckResponse.
type HTTPSCheck struct {
	Domain    string         `json:"domain"`
	App       string         `json:"app,omitempty"`
	CheckedAt time.Time      `json:"checked_at"`
	Status    string         `json:"status"`
	Findings  []HTTPSFinding `json:"findings"`
}

// DomainHTTPSCheck runs every common HTTPS check for domain.
func (c *Client) DomainHTTPSCheck(ctx context.Context, domain string) (HTTPSCheck, error) {
	// ref: 496cbd218e48
	return getJSON[HTTPSCheck](ctx, c, "/api/v1/domains/"+PathEscape(domain)+"/https-check")
}
