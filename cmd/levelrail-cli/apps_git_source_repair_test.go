package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsGitSourceRepoint_ExitsNonZeroUnlessMoved(t *testing.T) {
	for status, want := range map[string]int{"repointed": exitOK, "failed": exitAPIError, "skipped": exitAPIError} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req apiclient.GitSourceRepointRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			row := apiclient.GitSourceRepointRow{App: "web", Credential: "git_connection", CommitState: "found"}
			if !req.DryRun {
				row.Status = status
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(apiclient.GitSourceRepointResult{DryRun: req.DryRun, PlanHash: "h", Rows: []apiclient.GitSourceRepointRow{row}})
		}))
		code, stdout, stderr := runCLI("apps", "git-source", "repoint", "--from", "https://github.com/a/b", "--to", "https://github.com/c/b", "--yes", "--api-url", srv.URL, "--token", "t")
		srv.Close()
		if code != want {
			t.Errorf("%s: exit = %d, want %d (%s)", status, code, want, stderr)
		}
		if !strings.Contains(stdout, "the connected account") || !strings.Contains(stdout, "the last deployed commit exists there") {
			t.Errorf("%s: stdout = %q, want the credential and commit wording", status, stdout)
		}
	}
}
