package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// replacedLogin is the saved token a forced login is about to supersede.
type replacedLogin struct {
	name string
}

// savedLoginToReplace returns the profile's saved token only when it is not from env or flags,
// targets the same server, and the server still accepts it. Anything else is left alone.
func savedLoginToReplace(prog, profile, apiURL string, lookupEnv func(string) (string, bool)) (replacedLogin, bool) {
	if !strings.HasPrefix(credentialSource("", prog, profile), "profile") {
		return replacedLogin{}, false
	}
	creds, err := readCredentialsFile(prog, profile)
	if err != nil || creds.Token == "" || strings.TrimRight(creds.APIURL, "/") != strings.TrimRight(apiURL, "/") {
		return replacedLogin{}, false
	}
	for _, name := range []string{envLevelrailToken, envAPIToken} {
		if v, ok := lookupEnv(name); ok && v != "" {
			return replacedLogin{}, false
		}
	}
	info, err := verifyCredential(apiURL, creds.Token, durationEnv(lookupEnv, envVerifyTimeout, defaultVerifyTimeout))
	if err != nil || info.Kind != "token" || info.Name == "" {
		return replacedLogin{}, false
	}
	return replacedLogin{name: info.Name}, true
}

// revokeReplaced best-effort revokes the superseded token, only when its name matches exactly one other live token.
func revokeReplaced(ctx context.Context, c *authSessionClient, old replacedLogin, newID string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tokens, err := c.ListTokens(ctx)
	if err != nil {
		return
	}
	var match []string
	for _, t := range tokens {
		if t.Name == old.name && t.ID != newID && t.RevokedAt == nil {
			match = append(match, t.ID)
		}
	}
	if len(match) == 1 {
		_ = c.RevokeToken(ctx, match[0])
	}
}

// endReplacedToken lets the token a sign-in replaced in profile revoke itself, or says it is still active.
// It is sent only to the address and server it was saved for, and kept when the environment uses it too.
func endReplacedToken(prog, profile string, old credentials, lookupEnv func(string) (string, bool), stderr io.Writer) {
	now, err := readCredentialsFile(prog, profile)
	if old.Token == "" || (err == nil && now.Token == old.Token) {
		return
	}
	envToken, _ := lookupEnv(envAPIToken)
	var reason string
	switch {
	case err != nil:
		reason = err.Error()
	case strings.TrimRight(old.APIURL, "/") != strings.TrimRight(now.APIURL, "/"),
		old.InstanceID != "" && (old.InstanceID != now.InstanceID || old.Fingerprint != now.Fingerprint):
		reason = "it belongs to another server"
	case envToken == old.Token:
		reason = "the environment uses it"
	default:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := revokeTokenWithBearer(ctx, now.APIURL, old.Token, "self")
		var apiErr *apiError
		if err == nil || (errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized) {
			return
		}
		reason = err.Error()
	}
	_, _ = fmt.Fprintf(stderr, "The token this sign-in replaced is still active (%s). Revoke it in the dashboard if nothing else uses it.\n", sanitizeServerText(reason))
}
