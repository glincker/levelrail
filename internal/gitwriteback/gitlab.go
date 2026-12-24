package gitwriteback

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// GitLab treats one page as at most 100 entries; the page cap bounds a huge directory.
const (
	gitlabTreePageSize = 100
	gitlabTreeMaxPages = 10
)

// GitLab writes through the commits API, so a multi file change is one atomic
// commit. The author is the bot identity; the committer is the token's user.
type GitLab struct {
	HTTP *http.Client
	// API is the REST base, for example https://gitlab.com/api/v4.
	API string
}

var _ Provider = (*GitLab)(nil)

func (g *GitLab) do(ctx context.Context, token, method, path string, in, out any) error {
	return forgeCall(ctx, g.HTTP, "gitlab", token, method, strings.TrimRight(g.API, "/")+path, in, out)
}

// The project is addressed by its whole path, which may include subgroups.
func gitlabProject(r Repo) string {
	return "/projects/" + url.PathEscape(r.Owner+"/"+r.Name)
}

// DefaultBranch returns the project's default branch.
func (g *GitLab) DefaultBranch(ctx context.Context, token string, repo Repo) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.do(ctx, token, http.MethodGet, gitlabProject(repo), nil, &out); err != nil {
		return "", err
	}
	if out.DefaultBranch == "" {
		return "", errors.New("gitwriteback: repository has no default branch")
	}
	return out.DefaultBranch, nil
}

// GetFile reads one file at ref (default branch when empty).
func (g *GitLab) GetFile(ctx context.Context, token string, repo Repo, ref, p string) (File, error) {
	at := ref
	if at == "" {
		at = "HEAD"
	}
	var out struct {
		BlobID   string `json:"blob_id"`
		Size     int64  `json:"size"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	path := gitlabProject(repo) + "/repository/files/" + url.PathEscape(p) + "?ref=" + url.QueryEscape(at)
	if err := g.do(ctx, token, http.MethodGet, path, nil, &out); err != nil {
		return File{}, err
	}
	data, err := base64.StdEncoding.DecodeString(out.Content)
	if err != nil {
		return File{}, fmt.Errorf("gitwriteback: decode %s: %w", p, err)
	}
	return File{Path: p, Ref: ref, SHA: out.BlobID, Size: out.Size, Content: string(data)}, nil
}

// HeadCommit returns the sha a ref (default branch when empty) points at.
func (g *GitLab) HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := g.do(ctx, token, http.MethodGet, gitlabProject(repo)+"/repository/commits/"+url.PathEscape(ref), nil, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("%w: no commit at %s", ErrNotFound, ref)
	}
	return out.ID, nil
}

// ListDir lists one directory at ref (the root when path is empty).
func (g *GitLab) ListDir(ctx context.Context, token string, repo Repo, ref, p string) ([]Entry, error) {
	q := url.Values{"per_page": {strconv.Itoa(gitlabTreePageSize)}}
	if ref != "" {
		q.Set("ref", ref)
	}
	if p != "" {
		q.Set("path", p)
	}
	out := []Entry{}
	for page := 1; page <= gitlabTreeMaxPages; page++ {
		q.Set("page", strconv.Itoa(page))
		var items []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Path string `json:"path"`
		}
		if err := g.do(ctx, token, http.MethodGet, gitlabProject(repo)+"/repository/tree?"+q.Encode(), nil, &items); err != nil {
			return nil, err
		}
		for _, it := range items {
			kind := "file"
			if it.Type == "tree" {
				kind = "dir"
			}
			out = append(out, Entry{Path: it.Path, Type: kind, SHA: it.ID})
		}
		if len(items) < gitlabTreePageSize {
			break
		}
	}
	return out, nil
}

type gitlabAction struct {
	Action   string `json:"action"`
	FilePath string `json:"file_path"`
	Content  string `json:"content,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

// Commit writes the changes as one commit on req.Branch, creating the branch
// from req.Base when it does not exist yet.
func (g *GitLab) Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = g.DefaultBranch(ctx, token, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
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
	actions := make([]gitlabAction, 0, len(req.Changes))
	for _, c := range req.Changes {
		if c.Delete {
			actions = append(actions, gitlabAction{Action: "delete", FilePath: c.Path})
			continue
		}
		a := gitlabAction{Action: "update", FilePath: c.Path, Content: base64.StdEncoding.EncodeToString([]byte(c.Content)), Encoding: "base64"}
		_, err := g.GetFile(ctx, token, req.Repo, parent, c.Path)
		if errors.Is(err, ErrNotFound) {
			a.Action = "create"
		} else if err != nil {
			return CommitResult{}, err
		}
		actions = append(actions, a)
	}
	in := map[string]any{
		"branch": req.Branch, "commit_message": req.Message, "actions": actions,
		"author_name": req.Author.Name, "author_email": req.Author.Email,
	}
	// start_sha only ever creates: GitLab refuses it when the branch already exists.
	if !exists {
		in["start_sha"] = parent
	}
	var out struct {
		ID     string `json:"id"`
		WebURL string `json:"web_url"`
	}
	if err := g.do(ctx, token, http.MethodPost, gitlabProject(req.Repo)+"/repository/commits", in, &out); err != nil {
		return CommitResult{}, err
	}
	return CommitResult{Branch: req.Branch, Base: base, CommitSHA: out.ID, CommitURL: out.WebURL}, nil
}

func (g *GitLab) branchHead(ctx context.Context, token string, repo Repo, branch string) (sha string, exists bool, err error) {
	var out struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	err = g.do(ctx, token, http.MethodGet, gitlabProject(repo)+"/repository/branches/"+url.PathEscape(branch), nil, &out)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return out.Commit.ID, true, nil
}

// OpenPullRequest opens a merge request; Base defaults to the default branch.
func (g *GitLab) OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = g.DefaultBranch(ctx, token, req.Repo); err != nil {
			return PullRequest{}, err
		}
	}
	var out struct {
		IID    int    `json:"iid"`
		WebURL string `json:"web_url"`
	}
	in := map[string]string{"source_branch": req.Head, "target_branch": base, "title": req.Title, "description": req.Body}
	if err := g.do(ctx, token, http.MethodPost, gitlabProject(req.Repo)+"/merge_requests", in, &out); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{Number: out.IID, URL: out.WebURL, Head: req.Head, Base: base}, nil
}
