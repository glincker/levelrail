package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDatabasesMaintainWaitTimesOut(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"m1","state":"running","runs":[{"id":"m1","state":"running"}]}`))
	}))
	defer api.Close()
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"databases", "maintain", "db1", "--table", "t", "--action", "analyze", "--timeout", "1ns", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
	if code == exitOK || !strings.Contains(stderr.String(), "keeps running") {
		t.Fatalf("code %d, stderr %s", code, stderr.String())
	}
}
