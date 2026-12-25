// Package gitwriteback commits file changes to a connected repository as a
// bot identity, always on a branch and optionally with a pull request.
package gitwriteback

import (
	"context"
	"errors"
)

// Repo names one repository on the connected provider.
type Repo struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// Entry is one item of a directory listing.
type Entry struct {
	Path string `json:"path"`
	Type string `json:"type"` // file or dir
	Size int64  `json:"size,omitempty"`
	SHA  string `json:"sha"`
}

// File is a file read from a ref. Content is the decoded text.
type File struct {
	Path    string `json:"path"`
	Ref     string `json:"ref"`
	SHA     string `json:"sha"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
}

// Change is one file to write; Delete removes it and carries no content.
type Change struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Delete  bool   `json:"delete,omitempty"`
}

// Identity is the author and committer of a commit.
type Identity struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// CommitRequest is one commit to a branch. Base is the branch the new branch
// forks from (default branch when empty); an existing Branch is extended.
type CommitRequest struct {
	Repo    Repo     `json:"-"`
	Base    string   `json:"base,omitempty"`
	Branch  string   `json:"branch"`
	Message string   `json:"message"`
	Changes []Change `json:"changes"`
	Author  Identity `json:"-"`
	// BaseSHA, when set, is the commit the changes were computed from. Branch
	// must be new and starts there, so a later push to Base is never reverted.
	BaseSHA string `json:"-"`
}

// CommitResult says what was written.
type CommitResult struct {
	Branch    string `json:"branch"`
	Base      string `json:"base"`
	CommitSHA string `json:"commit_sha"`
	CommitURL string `json:"commit_url,omitempty"`
}

// PullRequestRequest opens a pull request from Head into Base.
type PullRequestRequest struct {
	Repo  Repo   `json:"-"`
	Head  string `json:"head"`
	Base  string `json:"base,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// PullRequest is an opened pull request.
type PullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Head   string `json:"head"`
	Base   string `json:"base"`
}

// Provider is one git host. Tokens are passed per call and never stored.
type Provider interface {
	DefaultBranch(ctx context.Context, token string, repo Repo) (string, error)
	GetFile(ctx context.Context, token string, repo Repo, ref, path string) (File, error)
	// HeadCommit returns the commit sha at ref (default branch when empty), or ErrUnsupported.
	HeadCommit(ctx context.Context, token string, repo Repo, ref string) (string, error)
	ListDir(ctx context.Context, token string, repo Repo, ref, path string) ([]Entry, error)
	Commit(ctx context.Context, token string, req CommitRequest) (CommitResult, error)
	OpenPullRequest(ctx context.Context, token string, req PullRequestRequest) (PullRequest, error)
}

// Errors the API maps to status codes.
var (
	ErrNotFound      = errors.New("gitwriteback: not found")
	ErrUnsupported   = errors.New("gitwriteback: not supported by this provider")
	ErrNeedsWriteApp = errors.New("gitwriteback: the git provider app lacks write access")
)

// ref: ed06192b5cb6
