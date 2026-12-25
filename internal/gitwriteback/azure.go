package gitwriteback

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

const (
	azureAPIVersion = "7.1"
	azureHeads      = "refs/heads/"
	// azurePRBodyMax is the longest description the pull request API takes.
	azurePRBodyMax = 4000
)

// Azure writes to one Azure DevOps organization or server collection through
// the pushes API, so a multi file change is one atomic commit. A repository's
// owner is its project.
type Azure struct {
	HTTP *http.Client
	// Instance is the organization root, for example https://dev.azure.com/ORG.
	Instance string
}

var _ Provider = (*Azure)(nil)

func (a *Azure) request(ctx context.Context, token, method string, repo Repo, tail string, q url.Values, in any) (*http.Request, error) {
	// ref: fa6b54e3cd8f
	if q == nil {
		q = url.Values{}
	}
	q.Set("api-version", azureAPIVersion)
	u := strings.TrimRight(a.Instance, "/") + "/" + url.PathEscape(repo.Owner) + "/_apis/git/repositories/" + url.PathEscape(repo.Name) + tail + "?" + q.Encode()
	req, err := forgeRequest(ctx, "azure-devops", method, u, in)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("", token)
	// Asks for a 401 in place of a redirect to the sign-in page.
	req.Header.Set("X-TFS-FedAuthRedirect", "Suppress")
	return req, nil
}

func (a *Azure) do(ctx context.Context, token, method string, repo Repo, tail string, q url.Values, in, out any) error {
	req, err := a.request(ctx, token, method, repo, tail, q, in)
	if err != nil {
		return err
	}
	err = mapForgeError(gitprovider.Execute(noRedirects(a.HTTP), req, "gitwriteback", "azure-devops", method+" "+req.URL.Redacted(), out))
	// An expired token can also be answered with the sign-in page itself and a 203.
	var notJSON *json.SyntaxError
	if errors.As(err, &notJSON) {
		return fmt.Errorf("%w: %w", ErrNeedsWriteApp, err)
	}
	return err
}

func (a *Azure) web(repo Repo, tail string) string {
	return strings.TrimRight(a.Instance, "/") + "/" + url.PathEscape(repo.Owner) + "/_git/" + url.PathEscape(repo.Name) + tail
}

// DefaultBranch returns the repository's default branch.
func (a *Azure) DefaultBranch(ctx context.Context, token string, repo Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"defaultBranch"`
	}
	if err := a.do(ctx, token, http.MethodGet, repo, "", nil, nil, &out); err != nil {
		return "", err
	}
	if out.DefaultBranch == "" {
		return "", errors.New("gitwriteback: repository has no default branch")
	}
	return strings.TrimPrefix(out.DefaultBranch, azureHeads), nil
}

// refHead returns the commit a full ref name points at.
func (a *Azure) refHead(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	var out struct {
		Value []struct {
			Name   string `json:"name"`
			Object string `json:"objectId"`
			Peeled string `json:"peeledObjectId"`
		} `json:"value"`
	}
	q := url.Values{"filter": {strings.TrimPrefix(ref, "refs/")}, "peelTags": {"true"}}
	if err := a.do(ctx, token, http.MethodGet, repo, "/refs", q, nil, &out); err != nil {
		return "", err
	}
	// The filter matches a prefix, so another branch may come back too.
	for _, r := range out.Value {
		if r.Name != ref {
			continue
		}
		if r.Peeled != "" {
			return r.Peeled, nil
		}
		return r.Object, nil
	}
	return "", fmt.Errorf("%w: no commit at %s", ErrNotFound, ref)
}

// HeadCommit returns the sha a branch, tag or full commit id (default branch when empty) points at.
func (a *Azure) HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	if isCommitSHA(ref) {
		return ref, nil
	}
	if ref == "" {
		var err error
		if ref, err = a.DefaultBranch(ctx, token, repo); err != nil {
			return "", err
		}
	}
	sha, err := a.refHead(ctx, token, repo, azureHeads+ref)
	if errors.Is(err, ErrNotFound) {
		return a.refHead(ctx, token, repo, "refs/tags/"+ref)
	}
	return sha, err
}

type azureItem struct {
	ObjectID  string `json:"objectId"`
	Kind      string `json:"gitObjectType"`
	Path      string `json:"path"`
	IsSymLink bool   `json:"isSymLink"`
}

func azureAt(sha string) url.Values {
	return url.Values{
		"versionDescriptor.version": {sha}, "versionDescriptor.versionType": {"commit"}, "$format": {"json"},
	}
}

// fileItem describes a regular file at a commit. A directory, link or submodule is not found.
func (a *Azure) fileItem(ctx context.Context, token string, repo Repo, sha, p string) (azureItem, error) {
	q := azureAt(sha)
	q.Set("path", "/"+p)
	var it azureItem
	if err := a.do(ctx, token, http.MethodGet, repo, "/items", q, nil, &it); err != nil {
		return it, err
	}
	if it.Kind != "blob" || it.IsSymLink {
		return it, fmt.Errorf("%w: %s is not a file", ErrNotFound, p)
	}
	return it, nil
}

// GetFile reads one file at ref (default branch when empty). The bytes come from
// the blob, since the items call converts other text encodings.
func (a *Azure) GetFile(ctx context.Context, token string, repo Repo, ref, p string) (File, error) {
	sha, err := a.HeadCommit(ctx, token, repo, ref)
	if err != nil {
		return File{}, err
	}
	it, err := a.fileItem(ctx, token, repo, sha, p)
	if err != nil {
		return File{}, err
	}
	req, err := a.request(ctx, token, http.MethodGet, repo, "/blobs/"+url.PathEscape(it.ObjectID), url.Values{"$format": {"octetstream"}}, nil)
	if err != nil {
		return File{}, err
	}
	data, err := forgeRaw(noRedirects(a.HTTP), req, "azure-devops")
	if err != nil {
		return File{}, err
	}
	return File{Path: p, Ref: ref, SHA: it.ObjectID, Size: int64(len(data)), Content: string(data)}, nil
}

// ListDir lists one directory at ref (the root when path is empty).
func (a *Azure) ListDir(ctx context.Context, token string, repo Repo, ref, p string) ([]Entry, error) {
	sha, err := a.HeadCommit(ctx, token, repo, ref)
	if err != nil {
		return nil, err
	}
	q := azureAt(sha)
	q.Set("scopePath", "/"+p)
	q.Set("recursionLevel", "OneLevel")
	var resp struct {
		Value []azureItem `json:"value"`
	}
	if err := a.do(ctx, token, http.MethodGet, repo, "/items", q, nil, &resp); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(resp.Value))
	for _, it := range resp.Value {
		name := strings.Trim(it.Path, "/")
		// The directory itself is part of the answer.
		if name == strings.Trim(p, "/") {
			continue
		}
		kind := "file"
		if it.Kind == "tree" {
			kind = "dir"
		}
		out = append(out, Entry{Path: name, Type: kind, SHA: it.ObjectID})
	}
	return out, nil
}

type azureChange struct {
	ChangeType string            `json:"changeType"`
	Item       map[string]string `json:"item"`
	NewContent map[string]string `json:"newContent,omitempty"`
}

// Commit writes the changes as one commit on req.Branch, creating the branch
// from req.Base when it does not exist yet.
func (a *Azure) Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = a.DefaultBranch(ctx, token, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
	parent := req.BaseSHA
	if parent == "" {
		var err error
		parent, err = a.refHead(ctx, token, req.Repo, azureHeads+req.Branch)
		if errors.Is(err, ErrNotFound) {
			parent, err = a.refHead(ctx, token, req.Repo, azureHeads+base)
		}
		if err != nil {
			return CommitResult{}, err
		}
	}
	changes := make([]azureChange, 0, len(req.Changes))
	for _, c := range req.Changes {
		it, err := a.fileItem(ctx, token, req.Repo, parent, c.Path)
		// Something that is there but is no regular file is never overwritten.
		if err != nil && (c.Delete || it.Kind != "" || !errors.Is(err, ErrNotFound)) {
			return CommitResult{}, err
		}
		ch := azureChange{ChangeType: "edit", Item: map[string]string{"path": "/" + c.Path}}
		switch {
		case c.Delete:
			ch.ChangeType = "delete"
		case err != nil:
			ch.ChangeType = "add"
		}
		if !c.Delete {
			ch.NewContent = map[string]string{"content": base64.StdEncoding.EncodeToString([]byte(c.Content)), "contentType": "base64encoded"}
		}
		changes = append(changes, ch)
	}
	who := gitIdentity{Name: req.Author.Name, Email: req.Author.Email}
	// The old commit id starts a new branch there, and refuses the push when an existing branch moved.
	in := map[string]any{
		"refUpdates": []map[string]string{{"name": azureHeads + req.Branch, "oldObjectId": parent}},
		"commits":    []map[string]any{{"comment": req.Message, "author": who, "committer": who, "changes": changes}},
	}
	var out struct {
		Commits []struct {
			ID string `json:"commitId"`
		} `json:"commits"`
	}
	if err := a.do(ctx, token, http.MethodPost, req.Repo, "/pushes", nil, in, &out); err != nil {
		return CommitResult{}, err
	}
	if len(out.Commits) == 0 || out.Commits[0].ID == "" {
		return CommitResult{}, errors.New("gitwriteback: azure-devops reported no commit for the push")
	}
	sha := out.Commits[0].ID
	return CommitResult{Branch: req.Branch, Base: base, CommitSHA: sha, CommitURL: a.web(req.Repo, "/commit/"+url.PathEscape(sha))}, nil
}

// OpenPullRequest opens a pull request; Base defaults to the default branch.
func (a *Azure) OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = a.DefaultBranch(ctx, token, req.Repo); err != nil {
			return PullRequest{}, err
		}
	}
	body := []rune(req.Body)
	if len(body) > azurePRBodyMax {
		body = body[:azurePRBodyMax]
	}
	var out struct {
		ID int `json:"pullRequestId"`
	}
	in := map[string]string{"sourceRefName": azureHeads + req.Head, "targetRefName": azureHeads + base, "title": req.Title, "description": string(body)}
	if err := a.do(ctx, token, http.MethodPost, req.Repo, "/pullrequests", nil, in, &out); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{Number: out.ID, URL: a.web(req.Repo, "/pullrequest/"+strconv.Itoa(out.ID)), Head: req.Head, Base: base}, nil
}
