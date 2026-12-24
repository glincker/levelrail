package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// SecretLeak is one secret name or key shape seen in an app's logs. It never holds a value.
type SecretLeak struct {
	ID          string     `json:"id"`
	App         string     `json:"app"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	Count       int64      `json:"count"`
	FirstSeen   time.Time  `json:"first_seen"`
	LastSeen    time.Time  `json:"last_seen"`
	DismissedAt *time.Time `json:"dismissed_at,omitempty"`
}

func secretLeaksPath(app string) string {
	// ref: a6014e94a60a
	return "/api/v1/apps/" + url.PathEscape(app) + "/secret-leaks"
}

// ListSecretLeaks returns the app's findings, with dismissed ones when asked.
func (c *Client) ListSecretLeaks(ctx context.Context, app string, includeDismissed bool) ([]SecretLeak, error) {
	path := secretLeaksPath(app)
	if includeDismissed {
		path += "?include_dismissed=true"
	}
	return getJSON[[]SecretLeak](ctx, c, path)
}

// DismissSecretLeak hides one finding of the app.
func (c *Client) DismissSecretLeak(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodPost, secretLeaksPath(app)+"/"+url.PathEscape(id)+"/dismiss", nil, nil)
}

// ResolveSecretLeak closes one finding as fixed at since. The server refuses with 409 when the secret was
// logged after that time, and reopens the finding on any later hit.
func (c *Client) ResolveSecretLeak(ctx context.Context, app, id string, since time.Time) error {
	body := struct {
		ResolvedSince time.Time `json:"resolved_since"`
	}{since}
	return c.do(ctx, http.MethodPost, secretLeaksPath(app)+"/"+url.PathEscape(id)+"/dismiss", body, nil)
}
