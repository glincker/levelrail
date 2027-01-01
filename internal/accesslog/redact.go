package accesslog

import (
	pathpkg "path"
	"strings"
)

const hooksPrefix = "/api/v1/hooks/"

// API paths that carry a secret in the segment after the prefix.
const (
	teamInvitesPrefix  = "/api/v1/team-invites/"
	heartbeatPrefix    = "/api/v1/heartbeat/"
	sessionLinksPrefix = "/api/v1/auth/session-links/"
)

// secretRequestPrefixes carry a secret request token: the page and its public API.
var secretRequestPrefixes = []string{"/secret-request/", "/public/secret-requests/"}

// GuestLinkPathPrefix is where an app host receives a guest link; the rest of the path is the secret.
const GuestLinkPathPrefix = "/_guest/"

// ShareLinkPathPrefix is where a one-time secret share link lives; the rest of the path is the token.
const ShareLinkPathPrefix = "/s/"

// secretHooks maps a hook kind to how many segments after it are safe to keep.
var secretHooks = map[string]int{
	"calendar": 0, "deploy-log-share": 0, "pipeline-status": 0, "tls-calendar": 0, "internal-ca": 0,
	"deploy": 1, "image-update": 1, "inbox": 1, "pages": 1, "pipeline": 1,
}

// RedactSecretPath hides the secret carried in a hook, link or token URL before the path is logged, counted or exported.
func RedactSecretPath(raw string) string {
	// ref: c5003ea5700a
	if raw == "" {
		return raw
	}
	// Clean first so /hooks/./pages/x/secret and doubled slashes cannot dodge the match.
	clean := pathpkg.Clean(raw)
	if strings.HasPrefix(clean, GuestLinkPathPrefix) {
		return GuestLinkPathPrefix + "redacted"
	}
	if strings.HasPrefix(clean, ShareLinkPathPrefix) {
		return ShareLinkPathPrefix + "redacted"
	}
	for _, p := range secretRequestPrefixes {
		if strings.HasPrefix(clean, p) {
			return p + "redacted"
		}
	}
	if out, ok := redactTokenSegment(clean); ok {
		return out
	}
	rest, ok := strings.CutPrefix(clean, hooksPrefix)
	if !ok {
		return raw
	}
	kind, tail, found := strings.Cut(rest, "/")
	keep, secret := secretHooks[kind]
	if !secret || !found {
		return raw
	}
	out := hooksPrefix + kind + "/"
	if keep == 1 {
		name, _, _ := strings.Cut(tail, "/")
		out += name + "/"
	}
	return out + "redacted"
}

// redactTokenSegment hides the token segment of API paths outside the hooks tree.
func redactTokenSegment(clean string) (string, bool) {
	for _, p := range []string{teamInvitesPrefix, heartbeatPrefix, sessionLinksPrefix} {
		rest, ok := strings.CutPrefix(clean, p)
		if !ok {
			continue
		}
		_, tail, found := strings.Cut(rest, "/")
		switch {
		case p == teamInvitesPrefix && rest == "accept":
			return "", false
		case p == sessionLinksPrefix && !found:
			// consume and preview take the token in the body.
			return "", false
		case found:
			return p + "redacted/" + tail, true
		}
		return p + "redacted", true
	}
	return "", false
}
