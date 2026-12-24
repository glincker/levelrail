package gitwriteback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/memory"
)

// ErrPullRequestUnsupported is returned by providers that can push a branch
// but have no API to open a pull request (a deploy key alone).
var ErrPullRequestUnsupported = errors.New("gitwriteback: this connection can push a branch but not open a pull request")

// SSH writes through a deploy key: shallow clone to a temp dir, commit, push
// the branch. The token argument of every method is ignored.
type SSH struct {
	URL  string
	Auth transport.AuthMethod
}

const sshMaxReadBytes = 2 << 20

// HeadCommit is not offered over a deploy key: there is no forge to post a status to.
func (s *SSH) HeadCommit(context.Context, string, Repo, string) (string, error) {
	return "", ErrUnsupported
}

// DefaultBranch reads the remote HEAD target.
func (s *SSH) DefaultBranch(ctx context.Context, _ string, _ Repo) (string, error) {
	// ref: ce8a2d51dbd8
	rem := git.NewRemote(memory.NewStorage(), &config.RemoteConfig{Name: "origin", URLs: []string{s.URL}})
	refs, err := rem.ListContext(ctx, &git.ListOptions{Auth: s.Auth})
	if err != nil {
		return "", sshErr("list remote", err)
	}
	for _, r := range refs {
		if r.Name() == plumbing.HEAD && r.Type() == plumbing.SymbolicReference {
			return r.Target().Short(), nil
		}
	}
	return "", errors.New("gitwriteback: remote has no default branch")
}

// clone makes a depth one clone of branch (the remote default when empty).
func (s *SSH) clone(ctx context.Context, branch string) (*git.Repository, func(), error) {
	dir, err := os.MkdirTemp("", "lr-wb-*")
	if err != nil {
		return nil, nil, fmt.Errorf("gitwriteback: temp dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	opts := &git.CloneOptions{URL: s.URL, Auth: s.Auth, Depth: 1, SingleBranch: true, Tags: git.NoTags}
	if branch != "" {
		opts.ReferenceName = plumbing.NewBranchReferenceName(branch)
	}
	repo, err := git.PlainCloneContext(ctx, dir, false, opts)
	if err != nil {
		cleanup()
		var noRef git.NoMatchingRefSpecError
		if errors.Is(err, plumbing.ErrReferenceNotFound) || errors.As(err, &noRef) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, sshErr("clone", err)
	}
	return repo, cleanup, nil
}

func (s *SSH) treeAt(ctx context.Context, ref string) (*object.Tree, func(), error) {
	repo, cleanup, err := s.clone(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	head, err := repo.Head()
	if err != nil {
		cleanup()
		return nil, nil, sshErr("read head", err)
	}
	c, err := repo.CommitObject(head.Hash())
	if err != nil {
		cleanup()
		return nil, nil, sshErr("read commit", err)
	}
	t, err := c.Tree()
	if err != nil {
		cleanup()
		return nil, nil, sshErr("read tree", err)
	}
	return t, cleanup, nil
}

// GetFile reads one file from a shallow clone at ref.
func (s *SSH) GetFile(ctx context.Context, _ string, _ Repo, ref, p string) (File, error) {
	t, cleanup, err := s.treeAt(ctx, ref)
	if err != nil {
		return File{}, err
	}
	defer cleanup()
	f, err := t.File(p)
	if err != nil {
		return File{}, ErrNotFound
	}
	if f.Size > sshMaxReadBytes {
		return File{}, errors.New("gitwriteback: file is too large to read")
	}
	rd, err := f.Reader()
	if err != nil {
		return File{}, sshErr("read file", err)
	}
	defer func() { _ = rd.Close() }()
	b, err := io.ReadAll(io.LimitReader(rd, sshMaxReadBytes))
	if err != nil {
		return File{}, sshErr("read file", err)
	}
	return File{Path: p, Ref: ref, SHA: f.Hash.String(), Size: f.Size, Content: string(b)}, nil
}

// ListDir lists one directory from a shallow clone at ref.
func (s *SSH) ListDir(ctx context.Context, _ string, _ Repo, ref, p string) ([]Entry, error) {
	t, cleanup, err := s.treeAt(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if p != "" && p != "." {
		if t, err = t.Tree(p); err != nil {
			return nil, ErrNotFound
		}
	}
	out := make([]Entry, 0, len(t.Entries))
	for _, e := range t.Entries {
		typ := "file"
		if !e.Mode.IsFile() {
			typ = "dir"
		}
		out = append(out, Entry{Path: path.Join(p, e.Name), Type: typ, SHA: e.Hash.String()})
	}
	return out, nil
}

// Commit applies the changes on a branch and pushes it, never forcing.
func (s *SSH) Commit(ctx context.Context, tok string, req CommitRequest) (CommitResult, error) {
	if req.BaseSHA != "" {
		return CommitResult{}, fmt.Errorf("%w: commit on a pinned base", ErrUnsupported)
	}
	base := req.Base
	if base == "" {
		var err error
		if base, err = s.DefaultBranch(ctx, tok, req.Repo); err != nil {
			return CommitResult{}, err
		}
	}
	// An existing branch is extended; otherwise fork it from base.
	repo, cleanup, err := s.clone(ctx, req.Branch)
	if errors.Is(err, ErrNotFound) {
		if repo, cleanup, err = s.clone(ctx, base); err != nil {
			return CommitResult{}, err
		}
		defer cleanup()
		wt, werr := repo.Worktree()
		if werr != nil {
			return CommitResult{}, sshErr("worktree", werr)
		}
		if err = wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(req.Branch), Create: true}); err != nil {
			return CommitResult{}, sshErr("create branch", err)
		}
	} else if err != nil {
		return CommitResult{}, err
	} else {
		defer cleanup()
	}
	wt, err := repo.Worktree()
	if err != nil {
		return CommitResult{}, sshErr("worktree", err)
	}
	if err := applyChanges(wt, req.Changes); err != nil {
		return CommitResult{}, err
	}
	sig := &object.Signature{Name: req.Author.Name, Email: req.Author.Email, When: time.Now()}
	h, err := wt.Commit(req.Message, &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		if errors.Is(err, git.ErrEmptyCommit) {
			return CommitResult{}, errors.New("gitwriteback: the change matches what the branch already has")
		}
		return CommitResult{}, sshErr("commit", err)
	}
	spec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", req.Branch, req.Branch))
	err = repo.PushContext(ctx, &git.PushOptions{RemoteName: "origin", RefSpecs: []config.RefSpec{spec}, Auth: s.Auth})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return CommitResult{}, sshErr("push", err)
	}
	return CommitResult{Branch: req.Branch, Base: base, CommitSHA: h.String()}, nil
}

// OpenPullRequest is unsupported: a deploy key has no pull request API.
func (s *SSH) OpenPullRequest(context.Context, string, PullRequestRequest) (PullRequest, error) {
	return PullRequest{}, ErrPullRequestUnsupported
}

func applyChanges(wt *git.Worktree, changes []Change) error {
	fs := wt.Filesystem
	for _, c := range changes {
		if c.Delete {
			if _, err := wt.Remove(c.Path); err != nil {
				return ErrNotFound
			}
			continue
		}
		if dir := filepath.Dir(c.Path); dir != "." {
			if err := fs.MkdirAll(dir, 0o755); err != nil {
				return sshErr("make directory", err)
			}
		}
		f, err := fs.Create(c.Path)
		if err != nil {
			return sshErr("write file", err)
		}
		_, werr := f.Write([]byte(c.Content))
		cerr := f.Close()
		if werr != nil || cerr != nil {
			return sshErr("write file", errors.Join(werr, cerr))
		}
		if _, err := wt.Add(c.Path); err != nil {
			return sshErr("stage file", err)
		}
	}
	return nil
}

// sshErr keeps the step and the transport error, never the key material.
func sshErr(step string, err error) error {
	return fmt.Errorf("gitwriteback: ssh %s: %w", step, err)
}
