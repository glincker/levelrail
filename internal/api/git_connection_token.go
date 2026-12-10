package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/store"
)

const (
	gitTokenRepoSample = 100
	gitTokenRevokeNote = "Delete the token yourself in your account's token settings on the host."
)

// gitTokenRequiredScopes are the scopes a token needs when the host can report them.
var gitTokenRequiredScopes = map[string][]string{
	gitProviderGitLab: {"api"},
}

// gitTokenDetails is what a host says a token can do.
type gitTokenDetails struct {
	Scopes       []string `json:"scopes,omitempty"`
	ScopesKnown  bool     `json:"scopes_known"`
	Missing      []string `json:"missing_scopes,omitempty"`
	RepoAccess   bool     `json:"repo_access"`
	RepoCount    int      `json:"repo_count"`
	RepoCountCap bool     `json:"repo_count_capped,omitempty"`
}

// connectionCloneToken is the access token of the connection recorded on name's
// git source, empty when none applies. It is released only for the source's own
// repository on the connection's own host, never to a team scoped caller or source.
func (rt *Router) connectionCloneToken(ctx context.Context, name, repoURL string) string {
	if rt.gitSources == nil || rt.gitConns == nil || rt.gitConnSecrets == nil || !gitHubAppTokenAllowed(ctx) {
		return ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil || gs.ConnectionID == "" || !sameRepoURL(gs.RepoURL, repoURL) {
		return ""
	}
	if _, inRequest := callerTeamScope(ctx); !inRequest && !gs.AppAuth {
		return ""
	}
	conn, err := rt.gitConns.GetGitConnection(ctx, gs.ConnectionID)
	if err == nil && !onConnectionHost(repoURL, conn) {
		rt.logger.Warn("api: git source is not on its connection's host, cloning without that credential",
			slog.String("name", name), slog.String("connection", conn.ID), slog.String("host", conn.Host))
		return ""
	}
	var token string
	if err == nil {
		_, token, err = rt.gitConnToken(ctx, conn.ID)
	}
	if err != nil {
		rt.logger.Warn("api: git connection token for clone unavailable", slog.String("name", name), slog.String("connection", gs.ConnectionID), slog.String("error", err.Error()))
		return ""
	}
	return token
}

// onConnectionHost reports whether repoURL has the host and port of the
// connection, and never downgrades an https connection to cleartext.
func onConnectionHost(repoURL string, conn store.GitConnection) bool {
	repo, err := url.Parse(repoURL)
	if err != nil {
		return false
	}
	inst, err := url.Parse(conn.InstanceURL)
	if err != nil || inst.Host == "" {
		return false
	}
	if repo.Scheme != "https" && (repo.Scheme != "http" || inst.Scheme != "http") {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "http" {
			return "80"
		}
		return "443"
	}
	return strings.EqualFold(repo.Hostname(), inst.Hostname()) && port(repo) == port(inst)
}

// gitConnAdminOnly refuses a team scoped caller attaching an instance connection to an app.
const gitConnAdminOnly = "connected git accounts are available to instance admins only"

type gitlabTokenInfoer interface {
	TokenInfo(ctx context.Context, instanceURL, accessToken string) (gitlabapp.TokenInfo, error)
}

// inspectGitToken asks the host what a token may do. Hosts that cannot report scopes leave ScopesKnown false.
func (rt *Router) inspectGitToken(ctx context.Context, provider string, conn store.GitConnection, token string) (gitTokenDetails, error) {
	var d gitTokenDetails
	opts := gitprovider.ListOptions{MaxItems: gitTokenRepoSample}
	var res gitprovider.ListResult
	var n int
	var err error
	switch provider {
	case gitProviderGitLab:
		if ti, ok := rt.gitlabAppClient.(gitlabTokenInfoer); ok {
			if info, terr := ti.TokenInfo(ctx, conn.InstanceURL, token); terr == nil {
				d.Scopes, d.ScopesKnown = info.Scopes, true
			}
		}
		ps, r, lerr := rt.gitlabAppClient.ListProjects(ctx, conn.InstanceURL, token, opts)
		res, err, n = r, lerr, len(ps)
	case gitProviderBitbucket:
		rs, r, lerr := rt.bitbucketAppClient.ListRepos(ctx, token, opts)
		res, err, n = r, lerr, len(rs)
	case gitProviderGitea, gitProviderForgejo:
		rs, r, lerr := rt.giteaAppClient.ListRepos(ctx, conn.InstanceURL, token, opts)
		res, err, n = r, lerr, len(rs)
	default:
		return d, fmt.Errorf("token inspection is not supported for %s", provider)
	}
	if err != nil {
		return d, fmt.Errorf("list repositories: %w", err)
	}
	d.RepoAccess, d.RepoCount, d.RepoCountCap = n > 0, n, res.Truncated
	if d.ScopesKnown {
		d.Missing = missingGitScopes(provider, d.Scopes)
	}
	return d, nil
}

func missingGitScopes(provider string, have []string) []string {
	set := make(map[string]bool, len(have))
	for _, s := range have {
		set[s] = true
	}
	var out []string
	for _, want := range gitTokenRequiredScopes[provider] {
		if !set[want] {
			out = append(out, want)
		}
	}
	return out
}

func joinGitScopes(scopes []string) string { return strings.Join(scopes, " ") }
