package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

// newGitDeployWaitServer lists only the old healthy attempt until the deploy
// POST, then adds one with outcome (none when outcome is empty).
func newGitDeployWaitServer(t *testing.T, outcome string) *httptest.Server {
	t.Helper()
	old := apiclient.DeployAttemptResource{ID: "dep_old", Status: "succeeded", Outcome: apiclient.DeployOutcomeHealthy}
	next := apiclient.DeployAttemptResource{ID: "dep_new", Status: outcome, Outcome: outcome, OutcomeReason: "build exploded"}
	posted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPut:
			_ = json.NewEncoder(w).Encode(gitSourceResource{ServiceName: "web", RepoURL: "https://github.com/acme/web", Branch: "main"})
		case r.Method == http.MethodPost:
			posted = true
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(apiclient.GitSourceDeployResult{App: "web", Branch: "main", Started: true})
		case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
			list := []apiclient.DeployAttemptResource{old}
			if posted && outcome != "" {
				list = []apiclient.DeployAttemptResource{next, old}
			}
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasSuffix(r.URL.Path, "/deploys/dep_new"):
			_ = json.NewEncoder(w).Encode(next)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runGitDeployWait(url string, extra ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	args := append([]string{"apps", "git-source"}, extra...)
	code := run("levelrail-cli-test", append(args, "--api-url", url), &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func TestRun_AppsGitSourceDeployWaitsForNewAttempt(t *testing.T) {
	set := []string{"set", "web", "--repo", "https://github.com/acme/web", "--deploy"}
	for _, args := range [][]string{{"deploy", "web"}, set} {
		srv := newGitDeployWaitServer(t, "failed")
		code, stdout, stderr := runGitDeployWait(srv.URL, args...)
		if code != exitDeployNotHealthy || !strings.Contains(stdout, "dep_new") || !strings.Contains(stdout, "build exploded") {
			t.Fatalf("args %v: code %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
}

func TestRun_AppsGitSourceDeployWaitNoNewAttemptFails(t *testing.T) {
	srv := newGitDeployWaitServer(t, "")
	code, stdout, stderr := runGitDeployWait(srv.URL, "deploy", "web", "--timeout", "50ms")
	if code != exitDeployTimeout || strings.Contains(stdout, "dep_old") {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestRun_AppsGitSourceSetDeployJSONIsOneObject(t *testing.T) {
	srv := newGitDeployWaitServer(t, "failed")
	code, stdout, stderr := runGitDeployWait(srv.URL, "set", "web", "--repo", "https://github.com/acme/web", "--deploy", "--json")
	var doc struct {
		RepoURL string             `json:"repo_url"`
		Deploy  *deploysWaitResult `json:"deploy"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one object: %q (%v), stderr %q", stdout, err, stderr)
	}
	if code != exitDeployNotHealthy || doc.RepoURL == "" || doc.Deploy == nil || doc.Deploy.DeployID != "dep_new" {
		t.Fatalf("code %d, stdout %q", code, stdout)
	}
}

func TestRun_AppsGitSourceDeployFailsOnSiblingService(t *testing.T) {
	for name, tc := range map[string]struct {
		outcome string
		code    int
	}{
		"failed":     {"failed", exitDeployNotHealthy},
		"no attempt": {"", exitDeployTimeout},
		"healthy":    {apiclient.DeployOutcomeHealthy, exitOK},
	} {
		posted := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			sibling := strings.Contains(r.URL.Path, "/web-worker/")
			attempt := apiclient.DeployAttemptResource{ID: "dep_new", Status: apiclient.DeployOutcomeHealthy, Outcome: apiclient.DeployOutcomeHealthy}
			if sibling {
				attempt = apiclient.DeployAttemptResource{ID: "dep_sib", Status: tc.outcome, Outcome: tc.outcome}
			}
			switch {
			case r.Method == http.MethodPost:
				posted = true
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(apiclient.GitSourceDeployResult{App: "web", Branch: "main", Started: true})
			case strings.HasSuffix(r.URL.Path, "/git-source"):
				_, _ = w.Write([]byte(`{"service_name":"web","additional_services":{"web-worker":{}}}`))
			case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
				list := []apiclient.DeployAttemptResource{}
				if posted && attempt.Outcome != "" {
					list = append(list, attempt)
				}
				_ = json.NewEncoder(w).Encode(list)
			case strings.Contains(r.URL.Path, "/deploys/dep_"):
				_ = json.NewEncoder(w).Encode(attempt)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		code, stdout, stderr := runGitDeployWait(srv.URL, "deploy", "web", "--timeout", "2s")
		srv.Close()
		if code != tc.code || (code != exitOK && !strings.Contains(stderr, `service "web-worker" was not deployed`)) {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, stdout, stderr)
		}
	}
}

// The owner "web" records no attempt of its own: its services fan out as web-<key>.
func TestRun_AppsGitSourceDeployFailsOnFanoutService(t *testing.T) {
	for name, tc := range map[string]struct {
		worker string
		code   int
	}{
		"partial failure": {"failed", exitDeployNotHealthy},
		"no attempt":      {"", exitDeployTimeout},
		"healthy":         {apiclient.DeployOutcomeHealthy, exitOK},
	} {
		posted := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			attempt := apiclient.DeployAttemptResource{ID: "dep_api", Status: apiclient.DeployOutcomeHealthy, Outcome: apiclient.DeployOutcomeHealthy}
			switch {
			case strings.Contains(r.URL.Path, "/web-worker/"):
				attempt = apiclient.DeployAttemptResource{ID: "dep_worker", Status: tc.worker, Outcome: tc.worker}
			case strings.Contains(r.URL.Path, "/web-docs/"):
				attempt = apiclient.DeployAttemptResource{ID: "dep_docs", Status: "failed", Outcome: "failed"}
			}
			switch {
			case r.Method == http.MethodPost:
				posted = true
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(apiclient.GitSourceDeployResult{App: "web", Branch: "main", Started: true})
			case strings.HasSuffix(r.URL.Path, "/git-source"):
				_, _ = w.Write([]byte(`{"service_name":"web","services":{"api":{},"worker":{}}}`))
			case r.URL.Path == "/api/v1/apps":
				_, _ = w.Write([]byte(`[{"name":"web-api"},{"name":"web-worker"},{"name":"web-docs"}]`))
			case r.URL.Path == "/api/v1/apps/web/group":
				_, _ = w.Write([]byte(`{"app_id":"web","services":[{"name":"web"},{"name":"web-api"},{"name":"web-worker"}]}`))
			case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
				list := []apiclient.DeployAttemptResource{}
				// web-docs shares the prefix but not the app, and deploys at the same time.
				owner := strings.HasSuffix(r.URL.Path, "/web/deploy-attempts")
				if !owner && posted && attempt.Outcome != "" {
					list = append(list, attempt)
				}
				_ = json.NewEncoder(w).Encode(list)
			case strings.Contains(r.URL.Path, "/deploys/dep_"):
				_ = json.NewEncoder(w).Encode(attempt)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		code, stdout, stderr := runGitDeployWait(srv.URL, "deploy", "web", "--timeout", "3s")
		srv.Close()
		if code != tc.code || (code != exitOK && !strings.Contains(stderr, `service "web-worker" was not deployed`)) || strings.Contains(stderr, "web-docs") || !strings.Contains(stderr, `service "web-api" deployed`) {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, stdout, stderr)
		}
	}
}
