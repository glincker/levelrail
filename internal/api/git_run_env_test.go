package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runRealGit drives the system git client, so the wire protocol is checked
// against the real implementation, including its large-push probe request.
func runRealGit(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...) //nolint:gosec // test-only, literal git with test-built args
	cmd.Dir = dir
	cmd.Env = append(cleanGitEnv(),
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=Dev", "GIT_AUTHOR_EMAIL=dev@example.com",
		"GIT_COMMITTER_NAME=Dev", "GIT_COMMITTER_EMAIL=dev@example.com",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// cleanGitEnv drops inherited GIT_* variables: under a git hook GIT_DIR points at the real repository.
func cleanGitEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			env = append(env, e)
		}
	}
	return env
}

func TestRunRealGit_IgnoresInheritedGitDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	hookRepo := t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(hookRepo, ".git"))
	t.Setenv("GIT_WORK_TREE", hookRepo)
	dir := t.TempDir()
	if out, err := runRealGit(t, dir, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Fatalf("init did not create .git in the test directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hookRepo, ".git")); err == nil {
		t.Fatal("git wrote into the inherited GIT_DIR")
	}
}
