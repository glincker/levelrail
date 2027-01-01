package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cgi" //nolint:gosec // test server only; the CVE is fixed in every Go we build with
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// liveGitHTTP serves the bare repositories under root over smart HTTP.
func liveGitHTTP(t *testing.T, root string) string {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), "git", "--exec-path").Output()
	if err != nil {
		t.Skipf("git is not available: %v", err)
	}
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skipf("git-http-backend is not available: %v", err)
	}
	srv := httptest.NewServer(&cgi.Handler{
		Path: backend,
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	})
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestComposeGit_Live(t *testing.T) {
	cp := startLiveCP(t)
	app := cp.name("gitcmp")
	root, work := t.TempDir(), t.TempDir()
	bare := filepath.Join(root, "repo.git")
	repoURL := liveGitHTTP(t, root) + "/repo.git"

	git := func(args ...string) string {
		out, err := gitPushGit(t, work, args...)
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(out)
	}
	compose := func(release string) string {
		return "services:\n  web:\n    image: " + liveImage + "\n    environment:\n      RELEASE: \"" + release + "\"\n"
	}
	commit := func(release string) string {
		if err := os.WriteFile(filepath.Join(work, "compose.yaml"), []byte(compose(release)), 0o600); err != nil {
			t.Fatalf("write compose file: %v", err)
		}
		git("add", "compose.yaml")
		git("commit", "-m", "release "+release)
		git("push", bare, "HEAD:refs/heads/main")
		return git("rev-parse", "HEAD")
	}
	git("init", "--bare", "--initial-branch=main", bare)
	git("init", "--initial-branch=main")
	before := commit("1")

	liveDeployStack(t, cp, app, compose("1"))
	var source struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	cp.must(t, http.MethodPut, "/api/v1/apps/"+app+"/compose-source", map[string]any{
		"repo_url": repoURL, "branch": "main", "compose_path": "compose.yaml",
	}, &source)
	if source.WebhookSecret == "" {
		t.Fatal("connecting the repository returned no webhook secret")
	}
	release := func() string {
		code, body := cp.json(t, http.MethodGet, "/api/v1/apps/"+app+"-web", nil)
		var out struct {
			Env map[string]string `json:"env"`
		}
		if code != http.StatusOK || json.Unmarshal(body, &out) != nil {
			return ""
		}
		return out.Env["RELEASE"]
	}
	liveEventually(t, liveDeployWait, "the first release", func() (bool, string) {
		got := release()
		return got == "1", got
	})

	after := commit("2")
	payload, err := json.Marshal(map[string]any{
		"ref": "refs/heads/main", "before": before, "after": after,
		"repository": map[string]string{"clone_url": repoURL, "html_url": repoURL},
		"commits":    []map[string]any{{"id": after, "modified": []string{"compose.yaml"}}},
	})
	if err != nil {
		t.Fatalf("encode push: %v", err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, cp.base+"/api/v1/webhooks/github/"+app, strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("build webhook: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-Hub-Signature-256", "sha256="+signHMAC(source.WebhookSecret, payload))
	resp, err := (&http.Client{Timeout: liveRequestLimit}).Do(req)
	if err != nil {
		t.Fatalf("send webhook: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		t.Fatalf("webhook status %d", resp.StatusCode)
	}

	liveEventually(t, liveDeployWait, "the pushed release", func() (bool, string) {
		got := release()
		if got != "2" {
			return false, "api RELEASE " + got
		}
		id := liveRunningContainer(t, app)
		if id == "" {
			return false, "no container"
		}
		env, err := liveDocker(t, "exec", id, "printenv", "RELEASE")
		return err == nil && env == "2", "container RELEASE " + env
	})
}
