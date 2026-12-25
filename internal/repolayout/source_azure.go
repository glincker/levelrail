package repolayout

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	azureCloudHost  = "dev.azure.com"
	azureLegacyHost = ".visualstudio.com"
	azureGitSegment = "_git"
	azureAPIVersion = "7.1"
)

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// IsAzureCloudHost reports whether host is Azure DevOps Services.
func IsAzureCloudHost(host string) bool {
	// ref: 515de070d956
	host = strings.ToLower(host)
	return host == azureCloudHost || strings.HasSuffix(host, azureLegacyHost)
}

// AzureAuth encodes a personal access token as basic auth with an empty user.
func AzureAuth(token string) string {
	if token == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(":"+token))
}

// AzureRepoAPI turns a repository URL (.../[project/]_git/repo) into its REST
// address on the same host. Cloud hosts are always read over https.
func AzureRepoAPI(u *url.URL) (string, bool) {
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	i := slices.Index(segs, azureGitSegment)
	if i < 0 || i != len(segs)-2 || !safeSegments(segs) {
		return "", false
	}
	prefix, repo := segs[:i], segs[i+1]
	host := strings.ToLower(u.Hostname())
	// The repository named like its project is addressed without the project.
	switch {
	case host == azureCloudHost && len(prefix) == 1,
		strings.HasSuffix(host, azureLegacyHost) && (len(prefix) == 0 || len(prefix) == 1 && strings.EqualFold(prefix[0], "DefaultCollection")):
		prefix = append(slices.Clone(prefix), repo)
	case len(prefix) == 0, host == azureCloudHost && len(prefix) != 2:
		return "", false
	}
	scheme := u.Scheme
	if IsAzureCloudHost(host) {
		scheme = "https"
	}
	return scheme + "://" + u.Host + "/" + escapePath(strings.Join(prefix, "/")) + "/_apis/git/repositories/" + url.PathEscape(repo), true
}

type azureSource struct {
	c               *http.Client
	api, ref, token string
}

func newAzureSource(client *http.Client, u *url.URL, branch, token string) (Source, error) {
	api, ok := AzureRepoAPI(u)
	if !ok {
		return nil, ErrUnsupportedHost
	}
	return &azureSource{c: client, api: api, ref: branch, token: token}, nil
}

func (s *azureSource) headers(accept string) map[string]string {
	h := map[string]string{"Accept": accept}
	if a := AzureAuth(s.token); a != "" {
		h["Authorization"] = a
	}
	return h
}

func (s *azureSource) items(q url.Values) string {
	kind := "branch"
	if commitSHA.MatchString(s.ref) {
		kind = "commit"
	}
	q.Set("versionDescriptor.version", s.ref)
	q.Set("versionDescriptor.versionType", kind)
	q.Set("api-version", azureAPIVersion)
	return s.api + "/items?" + q.Encode()
}

// DefaultBranch asks Azure DevOps for the repository's default branch.
func (s *azureSource) DefaultBranch(ctx context.Context) (string, error) {
	var out struct {
		DefaultBranch string `json:"defaultBranch"`
	}
	if err := getJSON(ctx, s.c, s.api+"?api-version="+azureAPIVersion, s.headers("application/json"), &out); err != nil {
		return "", err
	}
	return strings.TrimPrefix(out.DefaultBranch, "refs/heads/"), nil
}

func (s *azureSource) Paths(ctx context.Context) ([]string, bool, error) {
	var resp struct {
		Value []struct {
			Path     string `json:"path"`
			IsFolder bool   `json:"isFolder"`
		} `json:"value"`
	}
	if err := getJSON(ctx, s.c, s.items(url.Values{"recursionLevel": {"Full"}}), s.headers("application/json"), &resp); err != nil {
		return nil, false, err
	}
	out := make([]string, 0, len(resp.Value))
	for _, e := range resp.Value {
		if !e.IsFolder {
			out = append(out, strings.TrimPrefix(e.Path, "/"))
		}
	}
	return out, false, nil
}

func (s *azureSource) Read(ctx context.Context, p string, limit int) ([]byte, error) {
	q := url.Values{"path": {"/" + p}, "$format": {"octetStream"}}
	return readCapped(ctx, s.c, s.items(q), s.headers("application/octet-stream"), limit)
}
