package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// HTTPSFix mirrors internal/api's httpsFix.
type HTTPSFix struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	CLI   string `json:"cli,omitempty"`
	API   string `json:"api,omitempty"`
	// Body is the JSON sent with API.
	Body     json.RawMessage `json:"body,omitempty"`
	Replaces string          `json:"replaces,omitempty"`
	// Zone and Hosts name everything a zone-wide setting affects.
	Zone   string   `json:"zone,omitempty"`
	Hosts  []string `json:"hosts,omitempty"`
	Record string   `json:"record,omitempty"`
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

// ApplyHTTPSFix sends the request a fix describes as "METHOD /api/v1/...".
func (c *Client) ApplyHTTPSFix(ctx context.Context, fix HTTPSFix) error {
	method, path, ok := strings.Cut(fix.API, " ")
	if !ok || !strings.HasPrefix(path, "/api/v1/") {
		return fmt.Errorf("unsupported fix request: %q", fix.API)
	}
	var body any
	if len(fix.Body) > 0 {
		body = fix.Body
	}
	return c.do(ctx, method, path, body, nil)
}

// DomainHTTPSCheck runs every common HTTPS check for domain.
func (c *Client) DomainHTTPSCheck(ctx context.Context, domain string) (HTTPSCheck, error) {
	// ref: 496cbd218e48
	return getJSON[HTTPSCheck](ctx, c, "/api/v1/domains/"+PathEscape(domain)+"/https-check")
}
