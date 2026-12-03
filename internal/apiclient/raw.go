package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// rawBody makes decodeResponse hand back the response bytes unparsed.
type rawBody struct{ data []byte }

const maxRawRedirects = 10

// Raw sends one request to a path of this control plane and returns the
// response body. A non-2xx status is an *APIError, like every other call.
func (c *Client) Raw(ctx context.Context, method, target string, body []byte) ([]byte, error) {
	// ref: c1d9bdbc1cee
	path, err := c.rawPath(target)
	if err != nil {
		return nil, err
	}
	pinned := *c
	hc := *c.hc
	// The token must not follow a redirect to another origin.
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRawRedirects || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
			return errors.New("refusing redirect away from the control plane")
		}
		return nil
	}
	pinned.hc = &hc
	var out rawBody
	if _, err := pinned.doOnce(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	return out.data, nil
}

// rawPath turns target into a path on the configured server. Absolute URLs are
// accepted only for that same origin, so the token cannot be sent elsewhere.
func (c *Client) rawPath(target string) (string, error) {
	u, err := url.Parse(target)
	if err != nil || target == "" || strings.Contains(target, `\`) || strings.HasPrefix(target, "//") || u.Opaque != "" || u.User != nil {
		return "", errors.New("path must be an API path such as /api/v1/apps")
	}
	if u.Scheme != "" || u.Host != "" {
		base, err := url.Parse(c.baseURL)
		if err != nil || !strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
			return "", fmt.Errorf("refusing to send the API token to %q: only the configured control plane is allowed", u.Host)
		}
		target = strings.TrimPrefix(u.RequestURI(), strings.TrimRight(base.EscapedPath(), "/"))
	}
	return "/" + strings.TrimLeft(target, "/"), nil
}
