package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ParkedDeleteAndRestoreExit4(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"pending_approval":{"id":"ap1"}}`)
	}))
	t.Cleanup(api.Close)
	for _, args := range [][]string{{"apps", "delete", "web", "--yes"}, {"apps", "restore", "web"}} {
		var stdout, stderr bytes.Buffer
		code := run("lr", append(args, "--api-url", api.URL, "--token", "t"), &stdout, &stderr, envMap())
		if code != exitAPIError || !strings.Contains(stdout.String(), "waits for approval ap1") {
			t.Errorf("%v = %d %q %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestRun_ApproveParkedRestoreSaysRestoredAndStopped(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"approval":{"id":"ap1","service_name":"web","action":"restore_app","status":"approved"}}`)
	}))
	t.Cleanup(api.Close)
	stdout, stderr := runCLIExpectOK(t, []string{"deploy-approvals", "approve", "ap1", "--api-url", api.URL})
	out := stdout + stderr
	if !strings.Contains(out, `app "web" is restored but stopped`) || !strings.Contains(out, "apps start web") || strings.Contains(out, "now targets image") {
		t.Errorf("out = %q", out)
	}
}
