package gitprovider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Forge flavors whose REST API answers repository and commit lookups.
const (
	FlavorGitHub = "github"
	FlavorGitLab = "gitlab"
	FlavorGitea  = "gitea"
)

const maxSameOriginRedirects = 3

var errCrossOriginRedirect = errors.New("gitprovider: the api redirected to another host, the request was stopped")

// RepoTarget is one repository on one forge API.
type RepoTarget struct {
	Flavor string
	// APIBase is the REST root, for example https://api.github.com.
	APIBase string
	// Path is owner/name, or group/sub/name on GitLab.
	Path  string
	Token string
}

// RepoInfo is what the forge says about a repository now.
type RepoInfo struct {
	// Path differs from the asked one when the repository was renamed or moved.
	Path          string
	DefaultBranch string
}

// LookupRepo reads the repository, following only same-host redirects.
func LookupRepo(ctx context.Context, client *http.Client, t RepoTarget) (RepoInfo, error) {
	// ref: 3277a8574ae0
	var out struct {
		FullName          string `json:"full_name"`
		PathWithNamespace string `json:"path_with_namespace"`
		DefaultBranch     string `json:"default_branch"`
	}
	endpoint, err := t.repoURL()
	if err != nil {
		return RepoInfo{}, err
	}
	if err := t.get(ctx, client, endpoint, &out); err != nil {
		return RepoInfo{}, err
	}
	p := out.FullName
	if t.Flavor == FlavorGitLab {
		p = out.PathWithNamespace
	}
	return RepoInfo{Path: p, DefaultBranch: out.DefaultBranch}, nil
}

// CommitExists reports whether sha is in the repository. An error means unknown.
func CommitExists(ctx context.Context, client *http.Client, t RepoTarget, sha string) (bool, error) {
	endpoint, err := t.repoURL()
	if err != nil {
		return false, err
	}
	switch t.Flavor {
	case FlavorGitHub:
		endpoint += "/commits/" + url.PathEscape(sha)
	case FlavorGitLab:
		endpoint += "/repository/commits/" + url.PathEscape(sha)
	default:
		endpoint += "/git/commits/" + url.PathEscape(sha)
	}
	err = t.get(ctx, client, endpoint, nil)
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusUnprocessableEntity) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (t RepoTarget) repoURL() (string, error) {
	base := strings.TrimRight(t.APIBase, "/")
	if t.Flavor == FlavorGitLab {
		return base + "/projects/" + url.PathEscape(t.Path), nil
	}
	owner, name, ok := strings.Cut(t.Path, "/")
	if (t.Flavor != FlavorGitHub && t.Flavor != FlavorGitea) || !ok {
		return "", fmt.Errorf("gitprovider: cannot look up %q on flavor %q", t.Path, t.Flavor)
	}
	return base + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name), nil
}

func (t RepoTarget) get(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("gitprovider: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if t.Token != "" {
		req.Header.Set("Authorization", "Bearer "+t.Token)
	}
	// Go forwards Authorization to subdomains; a credential stays on the exact origin.
	guarded := *client
	guarded.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		first := via[0].URL
		if next.URL.Scheme != first.Scheme || next.URL.Host != first.Host || len(via) > maxSameOriginRedirects {
			return errCrossOriginRedirect
		}
		return nil
	}
	return Execute(&guarded, req, "gitprovider", t.Flavor, endpoint, out)
}
