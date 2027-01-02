package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func envOf(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestIdempotencyKey_Derivation(t *testing.T) {
	gh := envOf(map[string]string{"GITHUB_RUN_ID": "99", "GITHUB_RUN_ATTEMPT": "1"})
	a := idempotencyKey(gh, "deploy", "web", "img:1")
	if a == idempotencyKey(envOf(map[string]string{"GITHUB_RUN_ID": "99", "GITHUB_RUN_ATTEMPT": "2"}), "deploy", "web", "img:1") {
		t.Error("a new run attempt must get a new key")
	}
	if a == idempotencyKey(gh, "deploy", "web", "img:2") || a == idempotencyKey(gh, "promote", "web", "img:1") {
		t.Error("image and operation must change the key")
	}
	if !strings.HasPrefix(a, "lr-") || len(a) > 255 {
		t.Errorf("key shape = %q", a)
	}
	if got := idempotencyKey(envOf(map[string]string{"GITHUB_RUN_ID": " "}), "deploy", "web", "i"); got != "" {
		t.Errorf("key outside CI = %q, want none", got)
	}
}

func TestIdempotencyKey_EachCIRunIDGivesAStableKey(t *testing.T) {
	seen := map[string]string{}
	for _, name := range []string{"GITHUB_RUN_ID", "CI_PIPELINE_ID", "CIRCLE_WORKFLOW_ID", "BUILDKITE_BUILD_ID", "BUILD_TAG"} {
		env := envOf(map[string]string{name: "run-1"})
		key := idempotencyKey(env, "deploy", "web", "i")
		if key == "" || key != idempotencyKey(env, "deploy", "web", "i") {
			t.Errorf("%s: key %q is empty or not stable", name, key)
		}
		if other := seen[key]; other != "" {
			t.Errorf("%s and %s share a key", name, other)
		}
		seen[key] = name
	}
}

// Two backups or restarts in one CI run are both meant, so a key would drop the second.
func TestRun_BackupAndRestartRepeatsSendNoKeyInCI(t *testing.T) {
	t.Setenv("CI_PIPELINE_ID", "7")
	for _, args := range [][]string{
		{"backups", "trigger", "main", "--target", "bkt_1"},
		{"databases", "restart", "main"},
	} {
		var keys []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				keys = append(keys, r.Header.Get("Idempotency-Key"))
			}
			_, _ = io.WriteString(w, `{}`)
		}))
		for range 2 {
			_, out, errOut := runIaC(append(args, "--token", "t", "--api-url", srv.URL), map[string]string{"CI_PIPELINE_ID": "7"})
			t.Logf("%v: %q %q", args, out, errOut)
		}
		srv.Close()
		if len(keys) != 2 || keys[0] != "" || keys[1] != "" {
			t.Errorf("%v: keys = %q, want two requests without a key", args, keys)
		}
	}
}

// A repeat typed by hand must reach the server as a new request, a re-run CI job must not.
func TestRun_DeployRepeatSendsAKeyOnlyInCI(t *testing.T) {
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			keys = append(keys, r.Header.Get("Idempotency-Key"))
		}
		_, _ = io.WriteString(w, `{"name":"web","image":"web:2"}`)
	}))
	defer srv.Close()
	args := []string{"apps", "deploy", "web", "--image", "web:2", "--token", "t", "--api-url", srv.URL}
	for _, ci := range []bool{false, true} {
		keys = nil
		env := map[string]string{}
		if ci {
			env["CI_PIPELINE_ID"] = "7"
		}
		for range 2 {
			if code, out, errOut := runIaC(args, env); code != exitOK {
				t.Fatalf("exit = %d (%q %q)", code, out, errOut)
			}
		}
		if len(keys) != 2 || keys[0] != keys[1] || (keys[0] != "") != ci {
			t.Errorf("ci %v: keys = %q", ci, keys)
		}
	}
}

func TestIdempotencyKey_RetriedCIJobGetsANewKey(t *testing.T) {
	for run, job := range map[string]string{"CI_PIPELINE_ID": "CI_JOB_ID", "CIRCLE_WORKFLOW_ID": "CIRCLE_BUILD_NUM", "BUILDKITE_BUILD_ID": "BUILDKITE_JOB_ID"} {
		first := idempotencyKey(envOf(map[string]string{run: "7", job: "1"}), "restore", "main", "b")
		if first == idempotencyKey(envOf(map[string]string{run: "7", job: "2"}), "restore", "main", "b") {
			t.Errorf("%s: a retried job kept its key", run)
		}
	}
}

func TestRetryPolicyFromEnv(t *testing.T) {
	d := retryPolicyFromEnv(envOf(nil))
	if d.MaxRetries != defaultRetryMax || d.MaxWait != defaultMaxWait {
		t.Errorf("defaults = %+v", d)
	}
	p := retryPolicyFromEnv(envOf(map[string]string{envRetryMax: "5", envRetryMaxWait: "2m"}))
	if p.MaxRetries != 5 || p.MaxWait != 2*time.Minute {
		t.Errorf("parsed = %+v", p)
	}
	p = retryPolicyFromEnv(envOf(map[string]string{envRetryMax: "x", envRetryMaxWait: "30"}))
	if p.MaxRetries != defaultRetryMax || p.MaxWait != 30*time.Second {
		t.Errorf("fallback = %+v", p)
	}
}
