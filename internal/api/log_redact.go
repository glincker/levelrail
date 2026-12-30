package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/store"
)

// redactURLCredentials strips userinfo from a URL before it is logged:
// operators paste private repo URLs like https://<token>@host/repo.git,
// and url.URL.Redacted only masks a password, not a bare token username.
func redactURLCredentials(raw string) string {
	out, err := envredact.URLUserinfo(raw, "redacted")
	if err != nil {
		return "<unparseable url>"
	}
	return out
}

// maskRepoURL hides credentials embedded in a repo URL before a response or
// error carries it. A bare ssh login such as ssh://git@host is not a secret.
func maskRepoURL(raw string) string {
	if !strings.Contains(raw, "://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "<unparseable url>"
	}
	if u.User == nil {
		return raw
	}
	if _, hasPassword := u.User.Password(); u.Scheme == "ssh" && !hasPassword {
		return raw
	}
	return redactURLCredentials(raw)
}

// unmaskRepoURL returns name's stored repo URL when submitted is its masked
// form, so a client sending back what it read keeps the stored credential.
func (rt *Router) unmaskRepoURL(ctx context.Context, name, submitted string) (string, error) {
	if rt.gitSources == nil {
		return submitted, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return submitted, nil
	}
	if err != nil {
		return "", fmt.Errorf("load git source: %w", err)
	}
	if submitted != gs.RepoURL && submitted == maskRepoURL(gs.RepoURL) {
		return gs.RepoURL, nil
	}
	return submitted, nil
}
