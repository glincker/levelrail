package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestJobsCreateAcceptsOneWordCommand(t *testing.T) {
	var created scheduledTaskRequest
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&created)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(scheduledTaskResource{ID: "sct_1", Name: "up"})
	}))
	t.Cleanup(api.Close)
	args := []string{"jobs", "create", "--token", "t", "--api-url", api.URL, "web", "up", "--schedule", "0 1 * * *"}

	if code, _, errOut := runCLI(append(args, "--", "uptime")...); code != exitOK || strings.Join(created.Command, "|") != "uptime" {
		t.Errorf("create = %d %q command=%q", code, errOut, created.Command)
	}
	if code, _, errOut := runCLI(args...); code == exitOK || !strings.Contains(errOut, "a command is required after --") {
		t.Errorf("create without command = %d %q", code, errOut)
	}
}

func TestAppsDockerfileMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nope")
	for _, extra := range [][]string{nil, {"--print"}} {
		code, _, errOut := runCLI(append([]string{"apps", "dockerfile", dir}, extra...)...)
		if code == exitOK || !strings.Contains(errOut, "not found") || strings.Contains(errOut, "no starter Dockerfile") {
			t.Errorf("dockerfile %v = %d %q", extra, code, errOut)
		}
	}
}

func TestJobsNextNeverRuns(t *testing.T) {
	code, out, errOut := runCLI("jobs", "next", "--schedule", "0 0 31 2 *")
	if code == exitOK || out != "" || !strings.Contains(errOut, "never runs") {
		t.Errorf("next = %d %q %q", code, out, errOut)
	}
}

func TestAppsRequestsHelpListsForward(t *testing.T) {
	code, _, errOut := runCLI("apps", "requests", "--help")
	if code != exitOK || !strings.Contains(errOut, "apps requests forward") {
		t.Errorf("help = %d %q", code, errOut)
	}
}
