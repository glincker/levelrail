package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesGet(t *testing.T) {
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeResource{
			ID: "nd_1", Name: "web-1", Address: "10.0.0.1", Status: "ready",
			Schedulable: true, AcceptsAppWorkloads: true,
			CreatedAt: time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC),
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "get", "nd_1", "--api-url", srv.URL})
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET", gotMethod)
	}
	if gotPath != "/api/v1/nodes/nd_1" {
		t.Errorf("path = %q, want /api/v1/nodes/nd_1", gotPath)
	}
	if !strings.Contains(stdout, "id:") || !strings.Contains(stdout, "nd_1") {
		t.Errorf("stdout = %q, want the node's id field", stdout)
	}
	if !strings.Contains(stdout, "schedulable:") {
		t.Errorf("stdout = %q, want the schedulable field", stdout)
	}
}

func TestRun_NodesGet_IsLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeResource{ID: "nd_1", Name: "web-1", Status: "ready", IsLocal: true})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "get", "nd_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "local:") {
		t.Errorf("stdout = %q, want a local: line for an IsLocal node", stdout)
	}
}

func TestRun_NodesGet_JSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeResource{ID: "nd_1", Name: "web-1", Status: "ready"})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "get", "nd_1", "--api-url", srv.URL, "--json"})
	if !strings.Contains(stdout, `"id": "nd_1"`) {
		t.Errorf("stdout = %q, want the node as JSON", stdout)
	}
}

func TestRun_NodesGet_NotFound(t *testing.T) {
	srv := newJSONErrorServer(t, http.StatusNotFound, `{"error":"node not found"}`)

	stderr := runCLIExpectAPIError(t, []string{"nodes", "get", "nd_missing", "--api-url", srv.URL})
	if !strings.Contains(stderr, "node not found") {
		t.Errorf("stderr = %q, want the server's error message", stderr)
	}
}

func TestRun_NodesGet_NoID(t *testing.T) {
	assertUsageErrorMissingID(t, "get")
}

func TestRun_NodesGet_Help(t *testing.T) {
	_, stderr := runCLIExpectOK(t, []string{"nodes", "get", "-h"})
	if !strings.Contains(stderr, "nodes get") {
		t.Errorf("stderr = %q, want usage text", stderr)
	}
}

// assertUsageErrorMissingID runs "nodes <verb> <no args>" and asserts a
// missing-id usage error, the same shape assertUsageErrorMissingName
// (clitest_helpers_test.go) checks for "apps" subcommands.
func assertUsageErrorMissingID(t *testing.T, verb string) {
	t.Helper()
	stdout, stderr := new(strings.Builder), new(strings.Builder)
	got := run("levelrail-cli-test", []string{"nodes", verb}, stdout, stderr, envMap())
	if got != exitUsage {
		t.Fatalf("exit = %d, want %d", got, exitUsage)
	}
	if !strings.Contains(stderr.String(), "requires exactly one") {
		t.Errorf("stderr = %q, want a missing-id usage error", stderr.String())
	}
}

func TestRun_NodesGet_ShowsPlacedWorkloadsAndLabels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/nodes/node-b" {
			t.Errorf("path = %q, want the name passed through", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(nodeResource{
			ID: "nd_9", Name: "node-b", Status: "online", Address: "10.77.0.3",
			PlacedApps: []string{"m1-web"}, PlacedDatabases: []string{"m1-db"}, Labels: map[string]string{"disk": "ssd"},
		})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"nodes", "get", "node-b", "--api-url", srv.URL})
	for _, want := range []string{"m1-web", "m1-db", "disk=ssd", "10.77.0.3"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %s", want, stdout)
		}
	}
}

func TestRun_NodesGet_WindowsLimits(t *testing.T) {
	for _, tc := range []struct {
		os         string
		wantLimits bool
	}{{"windows", true}, {"linux", false}} {
		t.Run(tc.os, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(nodeResource{ID: "nd_1", Name: "win-1", Status: "ready",
					Agent: &apiclient.NodeAgentResource{OS: tc.os, Arch: "amd64", RuntimeKind: "docker-desktop"}})
			}))
			defer srv.Close()

			stdout, _ := runCLIExpectOK(t, []string{"nodes", "get", "nd_1", "--api-url", srv.URL})
			for _, want := range []string{"agent platform:          " + tc.os + "/amd64", "runtime:                 docker-desktop"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout = %q, want %q", stdout, want)
				}
			}
			if got := strings.Contains(stdout, "limits:"); got != tc.wantLimits {
				t.Errorf("limits block shown = %t, want %t; stdout = %q", got, tc.wantLimits, stdout)
			}
			for _, l := range windowsNodeLimits {
				if strings.Contains(stdout, l) != tc.wantLimits {
					t.Errorf("limit %q shown = %t, want %t", l, !tc.wantLimits, tc.wantLimits)
				}
			}
		})
	}
}

func TestNodesWait_PendingThenOnlineAndTimeout(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		st := "pending"
		if calls >= 3 {
			st = "online"
		}
		_, _ = w.Write([]byte(`{"id":"n1","name":"edge","status":"` + st + `"}`))
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	got := run("levelrail-cli-test", []string{"nodes", "wait", "n1", "--for", "online", "--poll-interval", "5ms", "--api-url", srv.URL, "--token", "x"}, &out, &errb, envMap())
	if got != exitOK || calls < 3 {
		t.Fatalf("exit = %d calls = %d stderr %s", got, calls, errb.String())
	}
	pending := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"n1","status":"pending"}`))
	}))
	defer pending.Close()
	got = run("levelrail-cli-test", []string{"nodes", "wait", "n1", "--for", "online", "--poll-interval", "5ms", "--timeout", "50ms", "--api-url", pending.URL, "--token", "x"}, &out, &errb, envMap())
	if got != exitDeployTimeout {
		t.Fatalf("exit = %d, want %d", got, exitDeployTimeout)
	}
}
