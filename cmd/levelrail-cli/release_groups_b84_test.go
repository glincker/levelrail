package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReleaseGroupWaitTimesOut(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"r1","status":"running"}`))
	}))
	defer api.Close()
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"release-groups", "run", "g", "--wait", "--timeout", "1ns", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
	if code == exitOK || !strings.Contains(stderr.String(), "keeps running") {
		t.Fatalf("code %d, stderr %s", code, stderr.String())
	}
}
