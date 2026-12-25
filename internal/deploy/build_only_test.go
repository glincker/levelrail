package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
)

func TestBuildOnlyRejectsDockerfileOutsideSource(t *testing.T) {
	p := New(nil, nil)
	_, err := p.BuildOnly(context.Background(), BuildOnlyRequest{
		SourceDir:  t.TempDir(),
		Type:       "dockerfile",
		Dockerfile: "../../outside/Dockerfile",
		Tag:        "x:1",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "dockerfile") {
		t.Fatalf("err = %v, want a dockerfile containment error", err)
	}
}

func TestBuildOnlyChecksBaseImages(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "Dockerfile"), []byte("FROM other:prod\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &fakeBuilder{result: &build.Result{Tag: "x:1"}}
	p := New(b, nil)
	var refuse error
	req := BuildOnlyRequest{SourceDir: src, Tag: "x:1", CheckBaseImage: func(_ context.Context, image string) error {
		if image != "other:prod" {
			t.Errorf("checked %q", image)
		}
		return refuse
	}}
	refuse = errors.New("refused")
	if _, err := p.BuildOnly(context.Background(), req, nil); !errors.Is(err, refuse) || b.lastReq.Tag != "" {
		t.Fatalf("err = %v, want a refusal before the build", err)
	}
	refuse = nil
	if _, err := p.BuildOnly(context.Background(), req, nil); err != nil || !b.lastReq.PullBase {
		t.Fatalf("err = %v, pull base %v", err, b.lastReq.PullBase)
	}
}

func TestRailpackCacheIDFromAppName(t *testing.T) {
	cases := []struct {
		name, service, repo, want string
	}{
		{"plain name", "web", "levelrail/web", "web"},
		{"sanitized", "My_App.v2", "levelrail/other", "my-app-v2"},
		{"empty name falls back to repo", "", "levelrail/shop", "shop"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBuilder{railpackResult: &build.Result{Tag: tc.repo + ":abc"}}
			p := New(b, &fakeServiceStore{})
			_, _ = p.Deploy(context.Background(), Request{
				ServiceName: tc.service, Service: railpackService(), SourceDir: t.TempDir(), CommitSHA: "abc", ImageRepo: tc.repo,
			}, nil)
			if got := b.lastRailpackReq.CacheID; got != tc.want {
				t.Fatalf("CacheID = %q, want %q", got, tc.want)
			}
		})
	}
}
