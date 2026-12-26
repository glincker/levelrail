package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

// linkSpyBuilder records which of its paths exist in the source when the build starts.
type linkSpyBuilder struct {
	deploy.ImageBuilder
	paths, seen []string
}

func (b *linkSpyBuilder) BuildRailpack(_ context.Context, req build.RailpackRequest, _ func(build.ProgressEvent)) (*build.Result, error) {
	for _, p := range b.paths {
		if _, err := os.Lstat(filepath.Join(req.SourceDir, p)); err == nil {
			b.seen = append(b.seen, p)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return &build.Result{Tag: req.Tag}, nil
}

func TestPipelineBuildSourceKeepsNoEscapingLinks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available for the file transport")
	}
	src := t.TempDir()
	if err := os.Symlink("../../../outside", filepath.Join(src, "cloned-away")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	repo, err := git.PlainInit(src, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("cloned-away"); err != nil {
		t.Fatal(err)
	}
	sha, err := wt.Commit("link", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.invalid", When: time.Now()}})
	if err != nil {
		t.Fatal(err)
	}

	a, db, _ := seedPipelinePromotion(t)
	if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "web-prod", RepoURL: "file://" + src, Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	spy := &linkSpyBuilder{paths: []string{"cloned-away", "x/y/up", "package.json"}}
	a.builder = deploy.New(spy, nil)
	var logs []string
	_, err = a.Build(t.Context(), pipeline.BuildRequest{
		App: "web-prod", Type: "railpack", SHA: sha.String(), Image: "levelrail/web-prod", Tag: "1",
		// Each link looks contained on its own; only following the chain leaves the source.
		AddFiles: func(_ context.Context, dir string) error {
			return errors.Join(
				os.MkdirAll(filepath.Join(dir, "x", "y"), 0o750),
				os.Symlink("../..", filepath.Join(dir, "x", "y", "up")),
				os.Symlink("x/y/up/../../../etc/passwd", filepath.Join(dir, "package.json")),
			)
		},
	}, func(l string) { logs = append(logs, l) })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"x/y/up"}; !slices.Equal(spy.seen, want) {
		t.Errorf("links the builder saw = %v, want only %v", spy.seen, want)
	}
	all := strings.Join(logs, "\n")
	for _, name := range []string{"cloned-away", "package.json"} {
		if !strings.Contains(all, `first: "`+name+`"`) {
			t.Errorf("build log does not name %s:\n%s", name, all)
		}
	}
}
