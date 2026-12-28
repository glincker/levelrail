package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// RevokeToken calls DELETE /api/v1/auth/tokens/{id}. Any redirect is a failure: a followed one
// turns into a GET, and a sign-in page answering 200 would report a live token as revoked.
func (c *Client) RevokeToken(ctx context.Context, id string) error {
	// ref: fad1b8343bc3
	hc := *c.hc
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	own := *c
	own.hc = &hc
	return own.do(ctx, http.MethodDelete, tokensPath+"/"+url.PathEscape(id), nil, nil)
}
