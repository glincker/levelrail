package gitwriteback

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Gitea writes through the multi file contents API (Gitea 1.20 or newer, and
// Forgejo), so a change is one atomic commit with an explicit author.
type Gitea struct {
	HTTP *http.Client
	// API is the REST base, for example https://gitea.example.com/api/v1.
	API string
}

var _ Provider = (*Gitea)(nil)

func (g *Gitea) do(ctx context.Context, token, method, path string, in, out any) error {
	return forgeCall(ctx, g.HTTP, "gitea", token, method, strings.TrimRight(g.API, "/")+path, in, out)
}

// DefaultBranch returns the repository's default branch.
func (g *Gitea) DefaultBranch(ctx context.Context, token string, repo Repo) (string, error) {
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

func giteaContentsPath(repo Repo, ref, p string) string {
	path := repoPath(repo) + "/contents"
	if p != "" {
		path += "/" + escapeFilePath(p)
	}
	if ref != "" {
		path += "?ref=" + url.QueryEscape(ref)
	}
	return path
}

// GetFile reads one file at ref (default branch when empty).
func (g *Gitea) GetFile(ctx context.Context, token string, repo Repo, ref, p string) (File, error) {
	var raw json.RawMessage
	if err := g.do(ctx, token, http.MethodGet, giteaContentsPath(repo, ref, p), nil, &raw); err != nil {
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
func (g *Gitea) HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	q := url.Values{"limit": {"1"}}
	if ref != "" {
		q.Set("sha", ref)
	}
	var out []struct {
		SHA string `json:"sha"`
	}
	if err := g.do(ctx, token, http.MethodGet, repoPath(repo)+"/commits?"+q.Encode(), nil, &out); err != nil {
		return "", err
	}
	if len(out) == 0 || out[0].SHA == "" {
		return "", fmt.Errorf("%w: no commit at %s", ErrNotFound, ref)
	}
	return out[0].SHA, nil
}

// ListDir lists one directory at ref (the root when path is empty).
func (g *Gitea) ListDir(ctx context.Context, token string, repo Repo, ref, p string) ([]Entry, error) {
	var items []contentItem
	if err := g.do(ctx, token, http.MethodGet, giteaContentsPath(repo, ref, p), nil, &items); err != nil {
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

type giteaFileOp struct {
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Content   string `json:"content,omitempty"`
	SHA       string `json:"sha,omitempty"`
}

// Commit writes the changes as one commit on req.Branch, creating the branch
// from req.Base when it does not exist yet.
func (g *Gitea) Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = g.DefaultBranch(ctx, token, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
	if req.BaseSHA != "" {
		return g.commitPinned(ctx, token, req, base)
	}
	exists, err := g.branchExists(ctx, token, req.Repo, req.Branch)
	if err != nil {
		return CommitResult{}, err
	}
	return g.writeFiles(ctx, token, req, base, exists)
}

// commitPinned creates the branch at the reviewed commit first, since the files call forks from a
// branch name only. A branch this call made is removed again when nothing could be written to it.
func (g *Gitea) commitPinned(ctx context.Context, token string, req CommitRequest, base string) (CommitResult, error) {
	var made struct {
		Commit struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	in := map[string]string{"new_branch_name": req.Branch, "old_ref_name": req.BaseSHA}
	if err := g.do(ctx, token, http.MethodPost, repoPath(req.Repo)+"/branches", in, &made); err != nil {
		return CommitResult{}, err
	}
	var err error
	// An old server ignores old_ref_name and forks from the default branch.
	if made.Commit.ID != req.BaseSHA {
		err = fmt.Errorf("%w: this server ignored the commit the branch should start from", ErrUnsupported)
	}
	var out CommitResult
	if err == nil {
		out, err = g.writeFiles(ctx, token, req, base, true)
	}
	if err != nil {
		drop := g.do(context.WithoutCancel(ctx), token, http.MethodDelete, repoPath(req.Repo)+"/branches/"+escapeFilePath(req.Branch), nil, nil)
		if drop != nil {
			err = errors.Join(err, fmt.Errorf("gitwriteback: remove unused branch %s: %w", req.Branch, drop))
		}
		return CommitResult{}, err
	}
	return out, nil
}

// writeFiles sends every change as one commit, on req.Branch when it exists, else on a new branch from base.
func (g *Gitea) writeFiles(ctx context.Context, token string, req CommitRequest, base string, exists bool) (CommitResult, error) {
	from := base
	if exists {
		from = req.Branch
	}
	ops := make([]giteaFileOp, 0, len(req.Changes))
	for _, c := range req.Changes {
		op := giteaFileOp{Operation: "update", Path: c.Path}
		f, err := g.GetFile(ctx, token, req.Repo, from, c.Path)
		switch {
		case errors.Is(err, ErrNotFound) && !c.Delete:
			op.Operation = "create"
		case err != nil:
			return CommitResult{}, err
		default:
			op.SHA = f.SHA
		}
		if c.Delete {
			op.Operation = "delete"
		} else {
			op.Content = base64.StdEncoding.EncodeToString([]byte(c.Content))
		}
		ops = append(ops, op)
	}
	who := gitIdentity{Name: req.Author.Name, Email: req.Author.Email}
	in := map[string]any{"branch": from, "message": req.Message, "author": who, "committer": who, "files": ops}
	if !exists {
		in["new_branch"] = req.Branch
	}
	var out struct {
		Commit struct {
			SHA     string `json:"sha"`
			HTMLURL string `json:"html_url"`
		} `json:"commit"`
	}
	if err := g.do(ctx, token, http.MethodPost, repoPath(req.Repo)+"/contents", in, &out); err != nil {
		return CommitResult{}, err
	}
	return CommitResult{Branch: req.Branch, Base: base, CommitSHA: out.Commit.SHA, CommitURL: out.Commit.HTMLURL}, nil
}

func (g *Gitea) branchExists(ctx context.Context, token string, repo Repo, branch string) (bool, error) {
	var out struct{}
	err := g.do(ctx, token, http.MethodGet, repoPath(repo)+"/branches/"+escapeFilePath(branch), nil, &out)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// OpenPullRequest opens a pull request; Base defaults to the default branch.
func (g *Gitea) OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error) {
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
