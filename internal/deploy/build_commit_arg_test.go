package deploy

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/build"
)

func TestDockerfileBuildCommitArg(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name       string
		dockerfile string
		commit     string
		args       map[string]string
		want       string
	}{
		{"declared", "FROM node\nARG LEVELRAIL_GIT_COMMIT\n", sha, nil, sha},
		{"not declared", "FROM node\n", sha, nil, ""},
		{"not a sha", "FROM node\nARG LEVELRAIL_GIT_COMMIT\n", "upload-1", nil, ""},
		{"explicit wins", "FROM node\nARG LEVELRAIL_GIT_COMMIT\n", sha, map[string]string{buildArgGitCommit: "v1"}, "v1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(tc.dockerfile), 0o600); err != nil {
				t.Fatal(err)
			}
			builder := &fakeBuilder{result: &build.Result{Tag: "levelrail/web:" + tc.commit}}
			svc := dockerfileService()
			svc.Build.Args = tc.args
			_, err := New(builder, &fakeServiceStore{}).Deploy(context.Background(), Request{
				ServiceName: "web", Service: svc, SourceDir: dir, CommitSHA: tc.commit, ImageRepo: "levelrail/web",
			}, nil)
			if err != nil {
				t.Fatalf("Deploy() error = %v", err)
			}
			if got := builder.lastReq.BuildArgs[buildArgGitCommit]; got != tc.want {
				t.Errorf("commit arg = %q, want %q", got, tc.want)
			}
		})
	}
}

// The static path passes its args through this helper, so the setting is checked here.
func TestCommitBuildArgFollowsSystemEnvSetting(t *testing.T) {
	ctx := context.Background()
	if got := withCommitBuildArg(ctx, nil, "abc1234")[buildArgGitCommit]; got != "abc1234" {
		t.Fatalf("on: got %q", got)
	}
	t.Setenv("APP_DEPLOY_SYSTEM_ENV", "false")
	if got := withCommitBuildArg(ctx, nil, "abc1234"); len(got) != 0 {
		t.Fatalf("off: got %v", got)
	}
}

func TestBuildServicePassesCommitBuildArg(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM node\nARG LEVELRAIL_GIT_COMMIT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	builder := &fakeBuilder{result: &build.Result{Tag: "stack-web:" + sha}}
	_, err := New(builder, nil).BuildService(context.Background(), Request{
		ServiceName: "stack-web", Service: dockerfileService(), SourceDir: dir, CommitSHA: sha, ImageRepo: "stack-web",
	}, nil)
	if err != nil {
		t.Fatalf("BuildService() error = %v", err)
	}
	if got := builder.lastReq.BuildArgs[buildArgGitCommit]; got != sha {
		t.Errorf("commit build arg = %q, want %q", got, sha)
	}
}
