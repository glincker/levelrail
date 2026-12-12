package gitwriteback

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// seedRemote makes a bare remote with one commit on main.
func seedRemote(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	r, err := git.PlainInit(work, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt, _ := r.Worktree()
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}
	if _, err := wt.Commit("init", &git.CommitOptions{Author: sig, Committer: sig}); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(root, "remote.git")
	if _, err := git.PlainClone(bare, true, &git.CloneOptions{URL: work}); err != nil {
		t.Fatal(err)
	}
	return bare
}

func TestSSHProviderRoundTrip(t *testing.T) {
	url := seedRemote(t)
	p := &SSH{URL: url}
	ctx := context.Background()
	repo := Repo{Owner: "a", Name: "b"}

	def, err := p.DefaultBranch(ctx, "", repo)
	if err != nil || def != "main" {
		t.Fatalf("default branch %q %v", def, err)
	}
	f, err := p.GetFile(ctx, "", repo, "", "README.md")
	if err != nil || f.Content != "hello\n" {
		t.Fatalf("get file %+v %v", f, err)
	}
	if _, err := p.GetFile(ctx, "", repo, "", "nope.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing file err %v", err)
	}

	req := CommitRequest{Repo: repo, Branch: "levelrail/x", Message: "add docs", Author: Identity{Name: "levelrail-bot", Email: "bot@example.com"},
		Changes: []Change{{Path: "docs/a.md", Content: "one\n"}}}
	res, err := p.Commit(ctx, "", req)
	if err != nil || res.Base != "main" || res.CommitSHA == "" {
		t.Fatalf("commit %+v %v", res, err)
	}
	// A second commit extends the same branch.
	req.Message, req.Changes = "more", []Change{{Path: "docs/b.md", Content: "two\n"}, {Path: "README.md", Delete: true}}
	if _, err := p.Commit(ctx, "", req); err != nil {
		t.Fatalf("extend branch: %v", err)
	}
	ents, err := p.ListDir(ctx, "", repo, "levelrail/x", "docs")
	if err != nil || len(ents) != 2 {
		t.Fatalf("list %+v %v", ents, err)
	}
	// The default branch is untouched and the author is the bot.
	if _, err := p.GetFile(ctx, "", repo, "main", "docs/a.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("main must not change: %v", err)
	}
	bare, _ := git.PlainOpen(url)
	ref, err := bare.Reference(plumbing.NewBranchReferenceName("levelrail/x"), true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := bare.CommitObject(ref.Hash())
	if c.Author.Name != "levelrail-bot" || c.Committer.Email != "bot@example.com" {
		t.Fatalf("identity %+v", c.Author)
	}
	if _, err := p.OpenPullRequest(ctx, "", PullRequestRequest{}); !errors.Is(err, ErrPullRequestUnsupported) {
		t.Fatalf("pr err %v", err)
	}
}
