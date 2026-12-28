package reqinspect

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ErrUnsafe means the request is not a read, so it is never replayed in a suite.
var ErrUnsafe = errors.New("only GET and HEAD requests are replayed")

// safeHeaders is all a suite replay carries, so no credential of the visitor can travel.
var safeHeaders = []string{"Accept", "Accept-Language", "User-Agent"}

var secretQueryHints = []string{"token", "key", "secret", "sig", "password", "passwd", "auth", "code", "session", "jwt"}

// SafeQuery drops query parameters whose name looks like a credential.
func SafeQuery(raw string) string {
	// ref: 2ccf13bb0f7f
	q, err := url.ParseQuery(raw)
	if err != nil {
		return ""
	}
	for name := range q {
		lower := strings.ToLower(name)
		for _, hint := range secretQueryHints {
			if strings.Contains(lower, hint) {
				q.Del(name)
				break
			}
		}
	}
	return q.Encode()
}

// SafeTarget is where a suite replay goes and who must own that route.
type SafeTarget struct {
	// Host replaces the captured hostname; empty keeps it.
	Host  string
	Owner string
	// Auth adds the server's own credentials for the target, such as a preview gate.
	Auth func(http.Header)
}

// ReplaySafe resends a captured GET or HEAD without the visitor's credentials.
// ownerOf must map the target host to target.Owner, so it cannot reach another app.
func (s *Store) ReplaySafe(ctx context.Context, rec *Record, target SafeTarget, ownerOf func(host string) string, clientIPHeaders ...string) (ReplayResult, error) {
	if rec.Method != http.MethodGet && rec.Method != http.MethodHead {
		return ReplayResult{}, ErrUnsafe
	}
	if err := rec.replayRefusal(); err != nil {
		return ReplayResult{}, err
	}
	clone := *rec
	route := rec.routeKey
	if target.Host != "" {
		clone.Host, route = target.Host, hostOnly(target.Host)
	}
	// The same rule as Replay: the route is the owner's, and the host is nobody else's.
	other := ownerOf(hostOnly(clone.Host))
	if ownerOf(route) != target.Owner || (other != "" && other != target.Owner) {
		return ReplayResult{}, ErrTarget
	}
	clone.Body = nil
	clone.RawQuery = SafeQuery(rec.RawQuery)
	clone.Header = http.Header{}
	for _, name := range safeHeaders {
		if v := rec.Header.Values(name); len(v) > 0 {
			clone.Header[name] = v
		}
	}
	return s.send(ctx, target.Owner, &clone, target.Auth, clientIPHeaders)
}
