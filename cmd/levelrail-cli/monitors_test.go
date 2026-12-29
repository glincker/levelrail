package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestMonitorsRotateToken_PrintsNewPingOnce(t *testing.T) {
	srv, rec := recordingServer(t, http.StatusOK, apiclient.Monitor{ID: "mon_1", Kind: "heartbeat", PingPath: "/ping/newtoken"})
	stdout, _ := runCLIExpectOK(t, []string{"monitors", "rotate-token", "mon_1", "--api-url", srv.URL})
	if rec.method != http.MethodPost || rec.path != "/api/v1/monitors/mon_1/rotate-token" {
		t.Fatalf("call = %+v", rec)
	}
	if strings.Count(stdout, "/ping/newtoken") != 1 || !strings.Contains(stdout, "token rotated") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestMonitorsRotateToken_NotFoundFails(t *testing.T) {
	srv, _ := recordingServer(t, http.StatusNotFound, map[string]string{"error": "monitor not found"})
	runCLIExpectAPIError(t, []string{"monitors", "rotate-token", "mon_x", "--api-url", srv.URL})
}

func TestMonitorsPauseResume_PatchesEnabled(t *testing.T) {
	for verb, want := range map[string]string{"pause": `"enabled":false`, "resume": `"enabled":true`} {
		srv, rec := recordingServer(t, http.StatusOK, apiclient.Monitor{ID: "mon_1"})
		stdout, _ := runCLIExpectOK(t, []string{"monitors", verb, "mon_1", "--api-url", srv.URL})
		if rec.method != http.MethodPatch || rec.path != "/api/v1/monitors/mon_1" || !strings.Contains(rec.body, want) {
			t.Fatalf("%s call = %+v", verb, rec)
		}
		if !strings.Contains(stdout, verb+"d") {
			t.Errorf("%s stdout = %q", verb, stdout)
		}
	}
}

func TestMonitorsEdit_SendsOnlyGivenFlags(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"mon_1","kind":"http","status_link":true,"link_confirm_failures":4}]`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		body = r.Method + " " + r.URL.Path + " " + string(b)
		_, _ = w.Write([]byte(`{"id":"mon_1","name":"Site","kind":"http","url":"https://example.com/ready","interval_seconds":30}`))
	}))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"edit", "mon_1", "--url", "https://example.com/ready", "--interval", "30s"}, `{"interval_seconds":30,"url":"https://example.com/ready"}`},
		{[]string{"edit", "mon_1", "--clear-headers", "--follow-redirects=false"}, `{"headers":{},"follow_redirects":false}`},
		{[]string{"edit", "mon_1", "--node", ""}, `{"node_id":""}`},
		{[]string{"update", "mon_1", "--link-recovery", "2m"}, `{"status_link":true,"link_confirm_failures":4,"link_recovery_seconds":120}`},
	} {
		body = ""
		stdout, _ := runCLIExpectOK(t, append(append([]string{"monitors"}, tc.args...), "--api-url", srv.URL))
		if body != "PATCH /api/v1/monitors/mon_1 "+tc.want {
			t.Errorf("%v sent %s, want %s", tc.args, body, tc.want)
		}
		if !strings.Contains(stdout, "https://example.com/ready every 30s") {
			t.Errorf("stdout = %q", stdout)
		}
	}
	body = ""
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", []string{"monitors", "edit", "mon_1", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitValidation || body != "" {
		t.Errorf("no flags: code = %d, sent %q", code, body)
	}
}

func TestMonitorsEdit_SDKCheckInsSendsExplicitValue(t *testing.T) {
	for flag, want := range map[string]string{"--sdk-check-ins": `{"sdk_check_ins":true}`, "--sdk-check-ins=false": `{"sdk_check_ins":false}`} {
		srv, rec := recordingServer(t, http.StatusOK, apiclient.Monitor{ID: "mon_1", Kind: "heartbeat"})
		runCLIExpectOK(t, []string{"monitors", "edit", "mon_1", flag, "--api-url", srv.URL})
		if rec.method != http.MethodPatch || strings.TrimSpace(rec.body) != want {
			t.Errorf("%s: %s %s, want %s", flag, rec.method, rec.body, want)
		}
	}
}
