package netguard

import (
	"errors"
	"net/http"
	"net/url"
)

// ErrRedirectBlocked keeps the text the vault package always returned.
var ErrRedirectBlocked = errors.New("vault redirected to another host or scheme")

// maxRedirects bounds same-host redirects; Vault itself only redirects standbys.
const maxRedirects = 3

// SameOriginRedirect refuses a redirect that leaves base's host or scheme, so custom
// token headers and a replayed body never reach another server.
func SameOriginRedirect(base *url.URL) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != base.Host || req.URL.Scheme != base.Scheme || len(via) > maxRedirects {
			return ErrRedirectBlocked
		}
		return nil
	}
}
