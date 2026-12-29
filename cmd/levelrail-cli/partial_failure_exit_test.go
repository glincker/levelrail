package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_PartialFailuresExitNonZero(t *testing.T) {
	prev := promptHidden
	promptHidden = func(io.Writer, string) (string, error) { return "pw", nil }
	t.Cleanup(func() { promptHidden = prev })
	const imageFail = `"failed":[{"id":"sha256:abc","error":"in use"}]`
	tests := []struct {
		name     string
		args     []string
		response string
		wantExit int
	}{
		{"images gc", []string{"images", "gc", "--apply"}, `{"removed":[],` + imageFail + `}`, exitCheckFailed},
		{"images rm", []string{"images", "rm", "abc", "--yes"}, `{"removed":[],` + imageFail + `}`, exitCheckFailed},
		{"images prune plan", []string{"images", "prune", "--unmanaged"}, `{"dry_run":true,` + imageFail + `}`, exitOK},
		{"builds kill-all", []string{"builds", "kill-all", "--yes"}, `{"canceled":[],"failed":[{"deploy_id":"d1","app":"web","error":"busy"}]}`, exitCheckFailed},
		{"compose down volumes", []string{"compose", "down", "stack", "--volumes"}, `{"removed":["web"],"volume_errors":["data: in use"]}`, exitCheckFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tt.response)
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			if got := run("lr", append(tt.args, "--api-url", srv.URL), &stdout, &stderr, envMap()); got != tt.wantExit {
				t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tt.wantExit, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRun_AppsDeploysList_LimitAppliesWithAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"id":"dep_new"},{"id":"dep_old"}]`)
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"apps", "deploys", "list", "web", "--all", "--limit", "1", "--json", "--api-url", srv.URL})
	if !strings.Contains(stdout, "dep_new") || strings.Contains(stdout, "dep_old") {
		t.Errorf("stdout = %q, want only the newest attempt", stdout)
	}
}
