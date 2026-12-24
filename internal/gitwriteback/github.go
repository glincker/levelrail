package gitwriteback

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// GitHub writes through the git data API (blobs, tree, commit, ref), so a
// multi file change is one atomic commit with an explicit author.
type GitHub struct {
	HTTP *http.Client
	// API is the REST base, for example https://api.github.com.
	API string
}

var _ Provider = (*GitHub)(nil)

func (g *GitHub) do(ctx context.Context, token, method, path string, in, out any) error {
	// ref: 9f4e847a6ef8
	var body *bytes.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("gitwriteback: encode %s: %w", path, err)
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.API, "/")+path, body)
	if err != nil {
		return fmt.Errorf("gitwriteback: build %s: %w", path, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	err = gitprovider.Execute(g.HTTP, req, "gitwriteback", "github", method+" "+path, out)
	return mapAPIError(err)
}

// mapAPIError turns provider statuses into the package's sentinels. The
// original error stays wrapped for logs, with the token never inside it.
func mapAPIError(err error) error {
	var apiErr *gitprovider.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	switch apiErr.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case http.StatusForbidden, http.StatusUnprocessableEntity:
		if strings.Contains(strings.ToLower(apiErr.Body), "resource not accessible") || strings.Contains(strings.ToLower(apiErr.Body), "permission") {
			return fmt.Errorf("%w: %w", ErrNeedsWriteApp, err)
		}
	}
	return err
}

func repoPath(r Repo) string {
	return "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Name)
}

func escapeFilePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// DefaultBranch returns the repository's default branch.
func (g *GitHub) DefaultBranch(ctx context.Context, token string, repo Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.do(ctx, token, http.MethodGet, repoPath(repo), nil, &out); err != nil {
		return "", err
	}
	if out.DefaultBranch == "" {
		return "", errors.New("gitwriteback: repository has no default branch")
	}
	return out.DefaultBranch, nil
}

type contentItem struct {
	Type     string `json:"type"`
	Path     string `json:"path"`
	SHA      string `json:"sha"`
	Size     int64  `json:"size"`
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

func contentsPath(repo Repo, ref, p string) string {
	q := ""
	if ref != "" {
		q = "?ref=" + url.QueryEscape(ref)
	}
	return repoPath(repo) + "/contents/" + escapeFilePath(p) + q
}

// GetFile reads one file at ref (default branch when empty).
func (g *GitHub) GetFile(ctx context.Context, token string, repo Repo, ref, p string) (File, error) {
	var raw json.RawMessage
	if err := g.do(ctx, token, http.MethodGet, contentsPath(repo, ref, p), nil, &raw); err != nil {
		return File{}, err
	}
	var item contentItem
	if err := json.Unmarshal(raw, &item); err != nil || item.Type != "file" {
		return File{}, fmt.Errorf("%w: %s is not a file", ErrNotFound, p)
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(item.Content, "\n", ""))
	if err != nil {
		return File{}, fmt.Errorf("gitwriteback: decode %s: %w", p, err)
	}
	return File{Path: item.Path, Ref: ref, SHA: item.SHA, Size: item.Size, Content: string(data)}, nil
}

// HeadCommit returns the sha a ref (default branch when empty) points at.
func (g *GitHub) HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	if ref == "" {
		var err error
		if ref, err = g.DefaultBranch(ctx, token, repo); err != nil {
			return "", err
		}
	}
	var out struct {
		SHA string `json:"sha"`
	}
	if err := g.do(ctx, token, http.MethodGet, repoPath(repo)+"/commits/"+url.PathEscape(ref), nil, &out); err != nil {
		return "", err
	}
	if out.SHA == "" {
		return "", fmt.Errorf("%w: no commit at %s", ErrNotFound, ref)
	}
	return out.SHA, nil
}

// ListDir lists one directory at ref (the root when path is empty).
func (g *GitHub) ListDir(ctx context.Context, token string, repo Repo, ref, p string) ([]Entry, error) {
	var items []contentItem
	if err := g.do(ctx, token, http.MethodGet, contentsPath(repo, ref, p), nil, &items); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		kind := "file"
		if it.Type == "dir" {
			kind = "dir"
		}
		out = append(out, Entry{Path: it.Path, Type: kind, Size: it.Size, SHA: it.SHA})
	}
	return out, nil
}

type gitIdentity struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type treeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
}

// Commit writes the changes as one commit on req.Branch, creating the branch
// from req.Base when it does not exist yet. It never moves a ref backwards.
func (g *GitHub) Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error) {
	repo := repoPath(req.Repo)
	base := req.Base
	if base == "" {
		var err error
		if base, err = g.DefaultBranch(ctx, token, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
	// With a pinned base the ref is only ever created, so GitHub refuses an existing branch.
	parent, exists := req.BaseSHA, false
	var err error
	if parent == "" {
		if parent, exists, err = g.branchHead(ctx, token, req.Repo, req.Branch); err != nil {
			return CommitResult{}, err
		}
	}
	if parent == "" {
		if parent, _, err = g.branchHead(ctx, token, req.Repo, base); err != nil {
			return CommitResult{}, err
		}
		if parent == "" {
			return CommitResult{}, fmt.Errorf("%w: base branch %q", ErrNotFound, base)
		}
	}
	var parentCommit struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := g.do(ctx, token, http.MethodGet, repo+"/git/commits/"+parent, nil, &parentCommit); err != nil {
		return CommitResult{}, err
	}
	entries := make([]treeEntry, 0, len(req.Changes))
	for _, c := range req.Changes {
		if c.Delete {
			entries = append(entries, treeEntry{Path: c.Path, Mode: "100644", Type: "blob"})
			continue
		}
		var blob struct {
			SHA string `json:"sha"`
		}
		in := map[string]string{"content": base64.StdEncoding.EncodeToString([]byte(c.Content)), "encoding": "base64"}
		if err := g.do(ctx, token, http.MethodPost, repo+"/git/blobs", in, &blob); err != nil {
			return CommitResult{}, err
		}
		sha := blob.SHA
		entries = append(entries, treeEntry{Path: c.Path, Mode: "100644", Type: "blob", SHA: &sha})
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err := g.do(ctx, token, http.MethodPost, repo+"/git/trees", map[string]any{"base_tree": parentCommit.Tree.SHA, "tree": entries}, &tree); err != nil {
		return CommitResult{}, err
	}
	who := gitIdentity{Name: req.Author.Name, Email: req.Author.Email}
	var commit struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
	}
	in := map[string]any{"message": req.Message, "tree": tree.SHA, "parents": []string{parent}, "author": who, "committer": who}
	if err := g.do(ctx, token, http.MethodPost, repo+"/git/commits", in, &commit); err != nil {
		return CommitResult{}, err
	}
	if exists {
		err = g.do(ctx, token, http.MethodPatch, repo+"/git/refs/heads/"+escapeFilePath(req.Branch), map[string]any{"sha": commit.SHA, "force": false}, nil)
	} else {
		err = g.do(ctx, token, http.MethodPost, repo+"/git/refs", map[string]string{"ref": "refs/heads/" + req.Branch, "sha": commit.SHA}, nil)
	}
	if err != nil {
		return CommitResult{}, err
	}
	return CommitResult{Branch: req.Branch, Base: base, CommitSHA: commit.SHA, CommitURL: commit.HTMLURL}, nil
}

// branchHead returns the head commit of a branch, and whether it exists.
func (g *GitHub) branchHead(ctx context.Context, token string, repo Repo, branch string) (sha string, exists bool, err error) {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err = g.do(ctx, token, http.MethodGet, repoPath(repo)+"/git/ref/heads/"+escapeFilePath(branch), nil, &ref)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return ref.Object.SHA, true, nil
}

// OpenPullRequest opens a pull request; Base defaults to the default branch.
func (g *GitHub) OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = g.DefaultBranch(ctx, token, req.Repo); err != nil {
			return PullRequest{}, err
		}
	}
	var out struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
	}
	in := map[string]string{"title": req.Title, "head": req.Head, "base": base, "body": req.Body}
	if err := g.do(ctx, token, http.MethodPost, repoPath(req.Repo)+"/pulls", in, &out); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{Number: out.Number, URL: out.HTMLURL, Head: req.Head, Base: base}, nil
}
