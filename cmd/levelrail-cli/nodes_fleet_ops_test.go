package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fleetOpsServer records each request and answers by "METHOD path".
func fleetOpsServer(t *testing.T, replies map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.Path
		*calls = append(*calls, key+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, replies[key])
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func TestRun_NodesHardware(t *testing.T) {
	srv, _ := fleetOpsServer(t, map[string]string{
		"GET /api/v1/nodes/nd_1/hardware": `{"node_id":"nd_1","reported":true,"status":"warn","message":"disk wear high"}`,
	})
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "hardware", "nd_1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "warn: disk wear high") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRun_NodesOSUpdates(t *testing.T) {
	srv, calls := fleetOpsServer(t, map[string]string{
		"GET /api/v1/nodes/nd_1/os-updates": `{"enabled":false}`,
		"PUT /api/v1/nodes/nd_1/os-updates": `{"enabled":true,"supported":true}`,
	})
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "os-updates", "nd_1", "--api-url", srv.URL})
	if strings.TrimSpace(stdout) != "off" {
		t.Errorf("get stdout = %q, want off", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"nodes", "os-updates", "nd_1", "--enabled", "--api-url", srv.URL})
	if strings.TrimSpace(stdout) != "on" || !strings.Contains((*calls)[1], `"enabled":true`) {
		t.Errorf("set stdout = %q, calls = %v", stdout, *calls)
	}
}

func TestRun_NodesPatchBatchStart(t *testing.T) {
	replies := map[string]string{
		"POST /api/v1/nodes/nd_1/patch/preview": `{"node_id":"nd_1","preview_id":"pv_1","packages":[{"name":"openssl"}]}`,
		"POST /api/v1/nodes/patch-batch":        `{"batch":{"id":"b1","status":"running","servers":[{"name":"one","status":"pending"}]}}`,
	}

	t.Run("without yes only previews", func(t *testing.T) {
		srv, calls := fleetOpsServer(t, replies)
		runCLIExpectOK(t, []string{"nodes", "patch-batch", "start", "nd_1", "--api-url", srv.URL})
		if len(*calls) != 1 {
			t.Errorf("calls = %v, want only the preview", *calls)
		}
	})

	t.Run("yes starts with the preview id", func(t *testing.T) {
		srv, calls := fleetOpsServer(t, replies)
		stdout, _ := runCLIExpectOK(t, []string{"nodes", "patch-batch", "start", "nd_1", "--yes", "--no-wait", "--api-url", srv.URL})
		if len(*calls) != 2 || !strings.Contains((*calls)[1], `"preview_id":"pv_1"`) || !strings.Contains((*calls)[1], `"confirm":true`) {
			t.Errorf("calls = %v", *calls)
		}
		if !strings.Contains(stdout, "b1  running") {
			t.Errorf("stdout = %q", stdout)
		}
	})
}

func TestRun_NodesPatchBatchStatusAndStop(t *testing.T) {
	srv, calls := fleetOpsServer(t, map[string]string{
		"GET /api/v1/nodes/patch-batch":       `{"batch":null}`,
		"POST /api/v1/nodes/patch-batch/stop": `{"batch":{"id":"b1","status":"running","stop_requested":true}}`,
	})
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "patch-batch", "status", "--api-url", srv.URL})
	if !strings.Contains(stdout, "no multi server update") {
		t.Errorf("status stdout = %q", stdout)
	}
	stdout, _ = runCLIExpectOK(t, []string{"nodes", "patch-batch", "stop", "--api-url", srv.URL})
	if !strings.Contains(stdout, "stop requested") || len(*calls) != 2 {
		t.Errorf("stop stdout = %q, calls = %v", stdout, *calls)
	}
}
