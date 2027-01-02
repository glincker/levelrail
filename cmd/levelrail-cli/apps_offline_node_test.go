package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsDeployOfflineNodeExitsNonZeroWithFix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"node worker-b is offline: bring the node back, or move the app with apps set-node <app> <node-id>","code":"node_offline"}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "deploy", "web", "--image", "levelrail/web:2", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got == exitOK {
		t.Fatalf("exit = 0, want non-zero")
	}
	if !strings.Contains(stderr.String(), "worker-b") || !strings.Contains(stderr.String(), "apps set-node") {
		t.Errorf("stderr = %q, want node name and fix", stderr.String())
	}
}

func TestRun_AppsRestartQueueWhileOfflineSendsOptIn(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "levelrail/web:1", Port: 3000})
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"apps", "restart", "web", "--queue-while-offline", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
	if got != exitOK || gotQuery != "queue_while_offline=true" {
		t.Fatalf("exit = %d query = %q stderr = %q", got, gotQuery, stderr.String())
	}
}

// A CI job that asked to wait must not go green while nothing was deployed.
func TestRun_AppsDeployWaitingForNode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"name":"web","image":"levelrail/web:1","port":3000,"deploy_id":"dep_9","waiting_for_node":{"node":"worker-b","expires_at":"2026-01-04T00:00:00Z"}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/apps/web") {
			_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "levelrail/web:1", Port: 3000})
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"accepted", nil, exitOK},
		{"with wait", []string{"--wait"}, exitDeployNotHealthy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append([]string{"apps", "deploy", "web", "--image", "levelrail/web:2", "--queue-while-offline", "--api-url", srv.URL}, tc.args...)
			if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != tc.want {
				t.Fatalf("exit = %d, want %d, stderr = %q", got, tc.want, stderr.String())
			}
			if out := stdout.String(); !strings.Contains(out, "worker-b") || !strings.Contains(out, "apps deploys cancel web dep_9") {
				t.Errorf("stdout = %q, want the node and the cancel command", out)
			}
		})
	}
}

func TestRun_AppsDeploySourceWaitingForNodeShowsTheWarning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"dep_9","status":"held","warning":"message not saved","waiting_for_node":{"node":"worker-b","expires_at":"2026-01-04T00:00:00Z"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"repo_url":"https://example.com/web.git","branch":"main","build_type":"dockerfile"}`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	args := []string{"apps", "deploy", "web", "--commit", "abc1234", "--message", "fix checkout", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d, stderr = %q", got, stderr.String())
	}
	if !strings.Contains(stderr.String(), "warning: message not saved") || !strings.Contains(stdout.String(), "worker-b") {
		t.Errorf("stdout = %q stderr = %q, want the wait and the warning", stdout.String(), stderr.String())
	}
}
