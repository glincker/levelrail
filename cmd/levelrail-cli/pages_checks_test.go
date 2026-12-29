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

func TestPagesChecks(t *testing.T) {
	clean := apiclient.StaticSiteChecks{Name: "docs", Score: 100, FilesScanned: 3, Checks: []apiclient.StaticSiteCheck{{ID: "index_html", Status: "ok", Title: "Home page present"}}}
	warned := clean
	warned.Score = 80
	warned.Checks = []apiclient.StaticSiteCheck{{ID: "large_file", Status: "warn", Title: "Large file", Path: "/a.bin"}}
	partial := clean
	partial.Truncated = true

	cases := []struct {
		name   string
		checks apiclient.StaticSiteChecks
		args   []string
		code   int
		want   string
	}{
		{name: "clean", checks: clean, args: []string{"--fail-on", "warn"}, code: exitOK, want: "no findings"},
		{name: "warn without gate", checks: warned, code: exitOK, want: "/a.bin"},
		{name: "warn gate", checks: warned, args: []string{"--fail-on", "warn"}, code: exitCheckFailed, want: "score 80"},
		{name: "fail gate ignores warn", checks: warned, args: []string{"--fail-on", "fail"}, code: exitOK, want: "Large file"},
		{name: "truncated", checks: partial, code: exitOK, want: "file limit"},
		{name: "json", checks: warned, args: []string{"--json", "--fail-on", "warn"}, code: exitCheckFailed, want: `"score": 80`},
		{name: "bad level", checks: clean, args: []string{"--fail-on", "info"}, code: exitUsage},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(c.checks)
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append([]string{"checks", "docs", "--api-url", srv.URL, "--token", "t"}, c.args...)
			code := runPages("levelrail-cli-test", args, &stdout, &stderr, envMap(), strings.NewReader(""))
			if code != c.code || !strings.Contains(stdout.String(), c.want) {
				t.Errorf("code = %d, stdout = %s, stderr = %s", code, stdout.String(), stderr.String())
			}
		})
	}
}
