package alerting

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// genericAuthFragment marks a bearer token in a generic webhook URL: a fragment is never sent over HTTP,
// so it needs no new column and leaves existing URLs as they were.
const genericAuthFragment = "auth="

// splitGenericAuth returns the URL to dial and the Authorization header. The fragment is always dropped,
// so a token cannot reach a request line or a transport error.
func splitGenericAuth(rawURL string) (cleanURL, authHeader string) {
	// ref: 7274bc5455dd
	base, frag, found := strings.Cut(rawURL, "#")
	if !found {
		return rawURL, ""
	}
	token, ok := strings.CutPrefix(frag, genericAuthFragment)
	if !ok || token == "" {
		return base, ""
	}
	// A bad escape keeps the typed text: url errors would echo the token.
	if decoded, err := url.PathUnescape(token); err == nil {
		token = decoded
	}
	return base, bearerPrefix + token
}

func postGeneric(ctx context.Context, client *http.Client, rawURL string, payload any) error {
	cleanURL, authHeader := splitGenericAuth(rawURL)
	return postJSONWithAuth(ctx, client, cleanURL, payload, authHeader)
}
