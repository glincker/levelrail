package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_EmptyListsNameTheNextStep(t *testing.T) {
	cases := []struct {
		name, response, header, want string
		args                         []string
	}{
		{"pages deploys", `{"deploys":[]}`, "DEPLOY", "pages deploy <dir|zip> --name docs", []string{"pages", "deploys", "docs"}},
		{"pages previews", `{"previews":[]}`, "BRANCH", "apps previews enable docs", []string{"pages", "previews", "docs"}},
		{"functions previews", `[]`, "OWN KV", "apps previews enable hello", []string{"functions", "previews", "hello"}},
		{"promotions", `{"items":[]}`, "STATE", "environments promote <project-id>", []string{"environments", "promotions", "env_1"}},
		{"promotions later page", `{"items":[]}`, "STATE", "no more rows", []string{"environments", "promotions", "env_1", "--cursor", "c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/git-source") {
					_, _ = w.Write([]byte(`{}`))
					return
				}
				_, _ = w.Write([]byte(tc.response))
			}))
			defer srv.Close()
			stdout, _ := runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL))
			if !strings.Contains(stdout, tc.want) || strings.Contains(stdout, tc.header) {
				t.Errorf("stdout = %q, want %q and no %q header", stdout, tc.want, tc.header)
			}
		})
	}
}

func TestRun_EmptyPreviewsWithoutGitSourceNameNoCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/git-source") {
			http.Error(w, `{"error":"no git source connected for this app"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"previews":[]}`))
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"pages", "previews", "docs", "--api-url", srv.URL})
	if !strings.Contains(stdout, `no previews of "docs" yet`) || strings.Contains(stdout, "previews enable") {
		t.Errorf("stdout = %q, want no enable hint", stdout)
	}
}
