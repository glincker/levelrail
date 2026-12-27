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

// fakeWakeServer reports the node online from the onlineAfter-th status read; 0 means never.
func fakeWakeServer(t *testing.T, onlineAfter int) *httptest.Server {
	t.Helper()
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/wake") {
			_ = json.NewEncoder(w).Encode(apiclient.NodeWakeResource{Configured: true, LastWakeAt: "2026-01-01T00:00:00Z"})
			return
		}
		reads++
		status := "offline"
		if onlineAfter > 0 && reads >= onlineAfter {
			status = "online"
		}
		_ = json.NewEncoder(w).Encode(apiclient.NodeResource{ID: "nd_1", Status: status})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRun_NodesWakeWaitUntilOnline(t *testing.T) {
	srv := fakeWakeServer(t, 2)
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "wake", "nd_1", "--wait", "--poll-interval", "1ms", "--api-url", srv.URL})
	if !strings.Contains(stdout, `node "nd_1" is online`) {
		t.Errorf("stdout = %q, want online", stdout)
	}
}

func TestRun_NodesWakeWaitTimesOut(t *testing.T) {
	srv := fakeWakeServer(t, 0)
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"nodes", "wake", "nd_1", "--wait", "--timeout", "20ms", "--poll-interval", "1ms", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitDeployTimeout {
		t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitDeployTimeout, stderr.String())
	}
	if !strings.Contains(stdout.String(), "nodes wake nd_1 --status") {
		t.Errorf("stdout = %q, want the status command", stdout.String())
	}
}
