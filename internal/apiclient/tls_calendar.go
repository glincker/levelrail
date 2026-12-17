package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// TLSCalendarToken is one expiry calendar feed token; Token and Path are set only on create.
type TLSCalendarToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	CreatedAt  time.Time  `json:"created_at"`
	CreatedBy  string     `json:"created_by,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Token      string     `json:"token,omitempty"`
	Path       string     `json:"path,omitempty"`
}

// TLSDigestTest is the outcome of sending a test digest.
type TLSDigestTest struct {
	Sent   int      `json:"sent"`
	Failed []string `json:"failed"`
}

// ListTLSCalendarTokens lists the live feed tokens.
func (c *Client) ListTLSCalendarTokens(ctx context.Context) ([]TLSCalendarToken, error) {
	// ref: 1c3322ed5b4f
	out, err := getJSON[struct {
		Tokens []TLSCalendarToken `json:"tokens"`
	}](ctx, c, "/api/v1/tls/calendar/tokens")
	return out.Tokens, err
}

// CreateTLSCalendarToken makes a feed token; the plaintext comes back once.
func (c *Client) CreateTLSCalendarToken(ctx context.Context, name, scope string) (TLSCalendarToken, error) {
	var out TLSCalendarToken
	err := c.do(ctx, http.MethodPost, "/api/v1/tls/calendar/tokens", map[string]string{"name": name, "scope": scope}, &out)
	return out, err
}

// RevokeTLSCalendarToken revokes a feed token.
func (c *Client) RevokeTLSCalendarToken(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/tls/calendar/tokens/"+url.PathEscape(id), nil, nil)
}

// TLSCalendarURL builds the feed URL for a token.
func (c *Client) TLSCalendarURL(token string) string {
	return c.baseURL + "/api/v1/tls/calendar.ics?token=" + url.QueryEscape(token)
}

// TestTLSDigest sends the certificate digest to the chosen channels now.
func (c *Client) TestTLSDigest(ctx context.Context) (TLSDigestTest, error) {
	var out TLSDigestTest
	err := c.do(ctx, http.MethodPost, "/api/v1/tls/digest/test", nil, &out)
	return out, err
}
