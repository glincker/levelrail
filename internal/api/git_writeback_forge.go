package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gitwriteback"
)

// writebackForge says which git host a write-back request means. The zero
// value is GitHub, through the App or a deploy key.
type writebackForge struct {
	// provider is empty for GitHub, else a git connection provider.
	provider string
	// connection picks one account; empty means the provider's default.
	connection string
}

// providerName is the provider as people read it.
func (f writebackForge) providerName() string {
	if f.provider == "" {
		return forgeGitHub
	}
	return f.provider
}

// auditDetail starts the audit detail of one write: where it went and through which account.
func (f writebackForge) auditDetail(repo gitwriteback.Repo) map[string]any {
	d := map[string]any{"repo": repo.Owner + "/" + repo.Name, "provider": f.providerName()}
	if f.connection != "" {
		d["connection"] = f.connection
	}
	return d
}

// heldDefaultConnection marks a held write that named no account.
const heldDefaultConnection = "default"

// heldRequestPath is the path an approver sees. A repository write also shows
// its provider and account; no other query key is stored.
func heldRequestPath(req agentRequest, r *http.Request) string {
	if !slices.Contains(agentGitWriteRoutes, req.Pattern) {
		return req.Path
	}
	q := url.Values{"provider": {forgeGitHub}}
	// An export always writes to GitHub and ignores the query, as GitHub ignores the account.
	if p := r.URL.Query().Get("provider"); p != "" && p != forgeGitHub && !strings.HasPrefix(routePath(req.Pattern), "/api/v1/apps/") {
		q.Set("provider", p)
		q.Set("connection", heldDefaultConnection)
		if c := r.URL.Query().Get("connection"); c != "" {
			q.Set("connection", c)
		}
	}
	// URL escaping keeps a "?" inside the path from posing as the query.
	return (&url.URL{Path: req.Path, RawQuery: q.Encode()}).String()
}

// writebackTarget reads ?provider= and ?connection= and checks the repository
// path for them. On a bad request it has already written the response.
func writebackTarget(w http.ResponseWriter, r *http.Request) (writebackForge, gitwriteback.Repo, bool) {
	repo := writebackRepo(r)
	q := r.URL.Query()
	f := writebackForge{provider: q.Get("provider"), connection: q.Get("connection")}
	switch f.provider {
	case "", forgeGitHub:
		return writebackForge{}, repo, true
	case gitProviderGitLab, gitProviderGitea, gitProviderForgejo, gitProviderBitbucket, gitProviderAzureDevOps:
	default:
		writeError(w, http.StatusBadRequest, "provider must be github, gitlab, gitea, forgejo, bitbucket or azure_devops")
		return f, repo, false
	}
	// Only GitLab nests groups, and no segment may walk the forge's API path.
	segments := strings.Split(repo.Owner, "/")
	if f.provider != gitProviderGitLab && len(segments) > 1 {
		segments = []string{""}
	}
	for _, s := range append(segments, repo.Name) {
		if s == "" || s == "." || s == ".." || strings.Contains(s, "\\") || (s == repo.Name && strings.Contains(s, "/")) {
			writeError(w, http.StatusBadRequest, "not a repository path")
			return f, repo, false
		}
	}
	return f, repo, true
}

// connectForge yields the credential for one repository. A connected
// account never falls back to a deploy key, which may belong to another host.
func (rt *Router) connectForge(ctx context.Context, f writebackForge, repo gitwriteback.Repo, write bool) (gitWriteCredential, error) {
	if f.provider == "" {
		prov, tok, err := rt.connectWriteback(ctx, repo.Owner, repo.Name, write)
		return gitWriteCredential{prov: prov, tok: tok, via: "github_app", anyDeployKey: true}, err
	}
	conn, err := rt.resolveGitConn(ctx, f.provider, f.connection)
	if err != nil {
		return gitWriteCredential{}, err
	}
	conn, token, err := rt.gitConnToken(ctx, conn.ID)
	if err != nil {
		return gitWriteCredential{}, err
	}
	cred := gitWriteCredential{tok: token, via: "git_connection", forge: writebackForge{provider: f.provider, connection: conn.ID}}
	cred.prov = rt.forgeProvider(f.provider, conn.InstanceURL)
	return cred, nil
}

// forgeProvider talks to one connected git host through its guarded client. Bitbucket Cloud
// has a single API address, so its instance URL never decides where a token goes.
func (rt *Router) forgeProvider(provider, instanceURL string) gitwriteback.Provider {
	base := strings.TrimRight(instanceURL, "/")
	client := gitprovider.NewGuardedClient()
	switch provider {
	case gitProviderGitLab:
		if c, ok := rt.gitlabAppClient.(*gitlabapp.Client); ok {
			client = c.HTTP
		}
		return &gitwriteback.GitLab{HTTP: client, API: base + "/api/v4"}
	case gitProviderBitbucket:
		if c, ok := rt.bitbucketAppClient.(*bitbucketapp.Client); ok {
			return &gitwriteback.Bitbucket{HTTP: c.HTTP, API: c.APIBaseURL}
		}
		return &gitwriteback.Bitbucket{HTTP: client}
	case gitProviderAzureDevOps:
		if c, ok := rt.azureDevOpsClient.(*azuredevops.Client); ok {
			client = c.HTTP
		}
		return &gitwriteback.Azure{HTTP: client, Instance: base}
	}
	if c, ok := rt.giteaAppClient.(*giteaapp.Client); ok {
		client = c.HTTP
	}
	return &gitwriteback.Gitea{HTTP: client, API: base + "/api/v1"}
}
