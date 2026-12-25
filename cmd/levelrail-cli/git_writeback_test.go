package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunGitPROpen_AzureDevOpsProject(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"number":5,"url":"https://dev.azure.com/acme/Shop/_git/app/pullrequest/5"}`))
	}))
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{
		"git", "pr", "open", "My Shop/app", "--provider", "azure_devops", "--connection", "gc_1",
		"--head", "levelrail/x", "--title", "t", "--api-url", srv.URL,
	})
	if got != "/api/v1/git/repos/My%20Shop/app/pulls?connection=gc_1&provider=azure_devops" || !strings.Contains(stdout, "Pull request #5") {
		t.Errorf("request = %q stdout = %q", got, stdout)
	}
}
