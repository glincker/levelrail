package gitwriteback

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

const (
	bitbucketCloudAPI = "https://api.bitbucket.org/2.0"
	bitbucketCloudWeb = "https://bitbucket.org/"
	// The page cap bounds a huge directory.
	bitbucketPageSize = 100
	bitbucketMaxPages = 10
)

// Bitbucket writes to Bitbucket Cloud through the source endpoint, so a multi
// file change is one atomic commit with the bot identity as its author.
type Bitbucket struct {
	HTTP *http.Client
	// API is the REST base; empty means Bitbucket Cloud.
	API string
}

var _ Provider = (*Bitbucket)(nil)

func (b *Bitbucket) url(repo Repo, tail string) string {
	// ref: 4981d978731e
	api := bitbucketCloudAPI
	if b.API != "" {
		api = strings.TrimRight(b.API, "/")
	}
	return api + "/repositories/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) + tail
}

// authorizeBitbucket: an API token is saved as email:token, anything else is an access token.
func authorizeBitbucket(req *http.Request, token string) {
	if email, secret, ok := strings.Cut(token, ":"); ok {
		req.SetBasicAuth(email, secret)
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
}

func (b *Bitbucket) send(req *http.Request, token string, out any) error {
	authorizeBitbucket(req, token)
	return mapForgeError(gitprovider.Execute(noRedirects(b.HTTP), req, "gitwriteback", "bitbucket", req.Method+" "+req.URL.Redacted(), out))
}

func (b *Bitbucket) do(ctx context.Context, token, method, fullURL string, in, out any) error {
	req, err := forgeRequest(ctx, "bitbucket", method, fullURL, in)
	if err != nil {
		return err
	}
	return b.send(req, token, out)
}

// DefaultBranch returns the repository's main branch.
func (b *Bitbucket) DefaultBranch(ctx context.Context, token string, repo Repo) (string, error) {
	var out struct {
		MainBranch struct {
			Name string `json:"name"`
		} `json:"mainbranch"`
	}
	if err := b.do(ctx, token, http.MethodGet, b.url(repo, ""), nil, &out); err != nil {
		return "", err
	}
	if out.MainBranch.Name == "" {
		return "", errors.New("gitwriteback: repository has no default branch")
	}
	return out.MainBranch.Name, nil
}

// refHead returns the commit a branch or tag points at; kind is branches or tags.
func (b *Bitbucket) refHead(ctx context.Context, token string, repo Repo, kind, name string) (string, error) {
	if !plainPath(name) {
		return "", fmt.Errorf("%w: ref %q", ErrNotFound, name)
	}
	var out struct {
		Target struct {
			Hash string `json:"hash"`
		} `json:"target"`
	}
	if err := b.do(ctx, token, http.MethodGet, b.url(repo, "/refs/"+kind+"/"+escapeFilePath(name)), nil, &out); err != nil {
		return "", err
	}
	if out.Target.Hash == "" {
		return "", fmt.Errorf("%w: no commit at %s", ErrNotFound, name)
	}
	return out.Target.Hash, nil
}

// HeadCommit returns the sha a branch, tag or full commit id (default branch when empty) points at.
func (b *Bitbucket) HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error) {
	if isCommitSHA(ref) {
		return ref, nil
	}
	if ref == "" {
		var err error
		if ref, err = b.DefaultBranch(ctx, token, repo); err != nil {
			return "", err
		}
	}
	sha, err := b.refHead(ctx, token, repo, "branches", ref)
	if errors.Is(err, ErrNotFound) {
		return b.refHead(ctx, token, repo, "tags", ref)
	}
	return sha, err
}

type bitbucketFile struct {
	Path       string   `json:"path"`
	Type       string   `json:"type"`
	Size       int64    `json:"size"`
	Attributes []string `json:"attributes"`
}

// fileMeta describes a regular file at a commit. A directory, link or submodule is not found.
func (b *Bitbucket) fileMeta(ctx context.Context, token string, repo Repo, sha, p string) (bitbucketFile, error) {
	var f bitbucketFile
	if !plainPath(p) {
		return f, fmt.Errorf("%w: path %q", ErrNotFound, p)
	}
	if err := b.do(ctx, token, http.MethodGet, b.url(repo, "/src/"+sha+"/"+escapeFilePath(p)+"?format=meta"), nil, &f); err != nil {
		return f, err
	}
	if f.Type != "commit_file" || !f.regular() {
		return f, fmt.Errorf("%w: %s is not a file", ErrNotFound, p)
	}
	return f, nil
}

func (f bitbucketFile) regular() bool {
	return !slices.Contains(f.Attributes, "link") && !slices.Contains(f.Attributes, "subrepository")
}

// GetFile reads one file at ref (default branch when empty). Bitbucket names no
// blob, so SHA is the commit the file was read from.
func (b *Bitbucket) GetFile(ctx context.Context, token string, repo Repo, ref, p string) (File, error) {
	sha, err := b.HeadCommit(ctx, token, repo, ref)
	if err != nil {
		return File{}, err
	}
	meta, err := b.fileMeta(ctx, token, repo, sha, p)
	if err != nil {
		return File{}, err
	}
	req, err := forgeRequest(ctx, "bitbucket", http.MethodGet, b.url(repo, "/src/"+sha+"/"+escapeFilePath(p)), nil)
	if err != nil {
		return File{}, err
	}
	authorizeBitbucket(req, token)
	data, err := forgeRaw(noRedirects(b.HTTP), req, "bitbucket")
	if err != nil {
		return File{}, err
	}
	return File{Path: p, Ref: ref, SHA: sha, Size: meta.Size, Content: string(data)}, nil
}

// ListDir lists one directory at ref (the root when path is empty).
func (b *Bitbucket) ListDir(ctx context.Context, token string, repo Repo, ref, p string) ([]Entry, error) {
	if p != "" && !plainPath(p) {
		return nil, fmt.Errorf("%w: path %q", ErrNotFound, p)
	}
	sha, err := b.HeadCommit(ctx, token, repo, ref)
	if err != nil {
		return nil, err
	}
	dir := "/src/" + sha + "/"
	if p != "" {
		dir += escapeFilePath(p) + "/"
	}
	q := url.Values{"pagelen": {strconv.Itoa(bitbucketPageSize)}}
	out := []Entry{}
	for range bitbucketMaxPages {
		var resp struct {
			Values []bitbucketFile `json:"values"`
			Next   string          `json:"next"`
		}
		if err := b.do(ctx, token, http.MethodGet, b.url(repo, dir+"?"+q.Encode()), nil, &resp); err != nil {
			return nil, err
		}
		for _, f := range resp.Values {
			kind := "file"
			if f.Type == "commit_directory" {
				kind = "dir"
			}
			out = append(out, Entry{Path: f.Path, Type: kind, Size: f.Size, SHA: sha})
		}
		// Only the page key is taken from the answer, never its address.
		next, err := url.Parse(resp.Next)
		if err != nil || next.Query().Get("page") == "" {
			break
		}
		q.Set("page", next.Query().Get("page"))
	}
	return out, nil
}

// Commit writes the changes as one commit on req.Branch, creating the branch
// from req.Base when it does not exist yet.
func (b *Bitbucket) Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = b.DefaultBranch(ctx, token, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
	parent := req.BaseSHA
	if parent == "" {
		var err error
		parent, err = b.refHead(ctx, token, req.Repo, "branches", req.Branch)
		if errors.Is(err, ErrNotFound) {
			parent, err = b.refHead(ctx, token, req.Repo, "branches", base)
		}
		if err != nil {
			return CommitResult{}, err
		}
	}
	body, contentType, err := b.commitForm(ctx, token, req, parent)
	if err != nil {
		return CommitResult{}, err
	}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url(req.Repo, "/src"), body)
	if err != nil {
		return CommitResult{}, fmt.Errorf("gitwriteback: build bitbucket request: %w", err)
	}
	post.Header.Set("Content-Type", contentType)
	if err := b.send(post, token, nil); err != nil {
		return CommitResult{}, err
	}
	web := bitbucketCloudWeb + url.PathEscape(req.Repo.Owner) + "/" + url.PathEscape(req.Repo.Name)
	res := CommitResult{Branch: req.Branch, Base: base, CommitURL: web + "/branch/" + escapeFilePath(req.Branch)}
	// The answer has no body. The commit exists even when its id cannot be read back.
	if sha, err := b.refHead(ctx, token, req.Repo, "branches", req.Branch); err == nil {
		res.CommitSHA, res.CommitURL = sha, web+"/commits/"+sha
	}
	return res, nil
}

// commitForm builds the upload. Naming the parent makes Bitbucket refuse the
// commit when the branch moved, and start a new branch at exactly that commit.
func (b *Bitbucket) commitForm(ctx context.Context, token string, req CommitRequest, parent string) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	fail := func(err error) (*bytes.Buffer, string, error) {
		return nil, "", fmt.Errorf("gitwriteback: encode bitbucket commit: %w", err)
	}
	for _, f := range [][2]string{
		{"message", req.Message}, {"author", req.Author.Name + " <" + req.Author.Email + ">"},
		{"branch", req.Branch}, {"parents", parent},
	} {
		if err := form.WriteField(f[0], f[1]); err != nil {
			return fail(err)
		}
	}
	for _, c := range req.Changes {
		meta, err := b.fileMeta(ctx, token, req.Repo, parent, c.Path)
		// Something that is there but is no regular file is never overwritten.
		if err != nil && (c.Delete || meta.Type != "" || !errors.Is(err, ErrNotFound)) {
			return nil, "", err
		}
		if c.Delete {
			if err := form.WriteField("files", "/"+c.Path); err != nil {
				return fail(err)
			}
			continue
		}
		disposition := multipart.FileContentDisposition("/"+c.Path, path.Base(c.Path))
		// An upload without the attribute would drop the executable bit.
		if slices.Contains(meta.Attributes, "executable") {
			disposition += `; x-attributes="executable"`
		}
		part, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {disposition}, "Content-Type": {"application/octet-stream"}})
		if err != nil {
			return fail(err)
		}
		if _, err := part.Write([]byte(c.Content)); err != nil {
			return fail(err)
		}
	}
	if err := form.Close(); err != nil {
		return fail(err)
	}
	return &buf, form.FormDataContentType(), nil
}

// OpenPullRequest opens a pull request; Base defaults to the main branch.
func (b *Bitbucket) OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error) {
	base := req.Base
	if base == "" {
		var err error
		if base, err = b.DefaultBranch(ctx, token, req.Repo); err != nil {
			return PullRequest{}, err
		}
	}
	side := func(branch string) map[string]any { return map[string]any{"branch": map[string]string{"name": branch}} }
	var out struct {
		ID int `json:"id"`
	}
	in := map[string]any{"title": req.Title, "description": req.Body, "source": side(req.Head), "destination": side(base)}
	if err := b.do(ctx, token, http.MethodPost, b.url(req.Repo, "/pullrequests"), in, &out); err != nil {
		return PullRequest{}, err
	}
	web := bitbucketCloudWeb + url.PathEscape(req.Repo.Owner) + "/" + url.PathEscape(req.Repo.Name) + "/pull-requests/" + strconv.Itoa(out.ID)
	return PullRequest{Number: out.ID, URL: web, Head: req.Head, Base: base}, nil
}
