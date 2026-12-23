package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_NodesMovesCancel(t *testing.T) {
	status, body := http.StatusAccepted, `{"id":"mv_1","kind":"app","resource":"web","status":"running","phase":"copy_volumes","cancel_requested":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"id":"mv_1","kind":"app","resource":"web","status":"rolled_back","phase":"done"}`)
			return
		}
		if r.URL.Path != "/api/v1/node-moves/mv_1/cancel" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	args := []string{"nodes", "moves", "cancel", "mv_1", "--wait", "--poll-interval", "1ms", "--api-url", srv.URL}

	if stdout, _ := runCLIExpectOK(t, args); !strings.Contains(stdout, "rolled_back") {
		t.Fatalf("stdout = %q", stdout)
	}

	status, body = http.StatusConflict, `{"error":"too late to cancel"}`
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got == exitOK || !strings.Contains(stderr.String(), "too late") {
		t.Fatalf("exit = %d, stderr = %q", got, stderr.String())
	}
}
