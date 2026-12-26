package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsVolumesWipe_RefusesWithoutYes(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		writeJSONResp(w, http.StatusOK, map[string]string{})
	}))
	t.Cleanup(srv.Close)

	var out, errb bytes.Buffer
	code := run("levelrail-cli", []string{"apps", "volumes", "wipe", "web", "data", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code == exitOK || calls != 0 {
		t.Fatalf("exit %d, %d calls", code, calls)
	}
	if !strings.Contains(errb.String(), "permanently deleted") || !strings.Contains(errb.String(), "--yes") {
		t.Fatalf("stderr %q", errb.String())
	}
}
