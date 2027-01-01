package apiclient

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// publicURLTimeout keeps a printed link from hanging on a slow server.
const publicURLTimeout = 5 * time.Second

// PublicURL is the address to print in links meant for a browser or another machine: the
// dashboard address set on the server, else the address this client talks to. No trailing slash.
// Only signed-in callers are told, so a client without a token gets its own address back.
func (c *Client) PublicURL(ctx context.Context) string {
	// ref: 288ae6c205aa
	fallback := withoutUserinfo(strings.TrimRight(c.BaseURL(), "/"))
	if c.token == "" {
		return fallback
	}
	ctx, cancel := context.WithTimeout(ctx, publicURLTimeout)
	defer cancel()
	out, err := c.GetDashboardURL(ctx)
	if err != nil {
		return fallback
	}
	u, err := url.Parse(strings.TrimSpace(out.EffectiveURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return fallback
	}
	return u.Scheme + "://" + u.Host
}

// withoutUserinfo drops a login from raw, since a printed link is shared. An address that may hold
// one but cannot be read as a URL is not printed at all.
func withoutUserinfo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Host == "" && strings.Contains(raw, "@")) {
		return ""
	}
	if u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}
