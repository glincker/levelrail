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

func TestRunGitHubAppUseExisting(t *testing.T) {
	var gotPath string
	var got apiclient.ExistingGitHubAppRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.GitHubAppExistingResource{AppID: got.AppID, Name: "Demo"})
	}))
	defer srv.Close()

	cases := []struct {
		name     string
		args     []string
		wantPath string
		wantExit int
		// wantReplaced is the connected app id a replace must send.
		wantReplaced int64
	}{
		{"preview", nil, "/api/v1/github-app/existing/preview", exitOK, 0},
		{"save", []string{"--save", "--update-webhook"}, "/api/v1/github-app/existing", exitOK, 0},
		{"replace", []string{"--save", "--replace", "5"}, "/api/v1/github-app/existing", exitOK, 5},
		{"webhook without save", []string{"--update-webhook"}, "", exitUsage, 0},
		{"positional key", []string{"SECRET-KEY"}, "", exitUsage, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPath, got = "", apiclient.ExistingGitHubAppRequest{}
			var stdout, stderr bytes.Buffer
			args := append([]string{"--app-id", "7", "--private-key-file", "-", "--api-url", srv.URL}, tc.args...)
			code := runGitHubAppUseExisting("cli", args, &stdout, &stderr, envMap(), strings.NewReader("SECRET-KEY"))
			if code != tc.wantExit || gotPath != tc.wantPath {
				t.Fatalf("exit = %d path = %q, want %d %q; stderr = %s", code, gotPath, tc.wantExit, tc.wantPath, stderr.String())
			}
			if got.ConnectedAppID != tc.wantReplaced || got.Replace != (tc.wantReplaced != 0) {
				t.Errorf("sent replace %v of app %d, want app %d", got.Replace, got.ConnectedAppID, tc.wantReplaced)
			}
			if strings.Contains(stdout.String()+stderr.String(), "SECRET-KEY") {
				t.Errorf("output leaks the key: %s %s", stdout.String(), stderr.String())
			}
		})
	}
}
