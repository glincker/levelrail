package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentActivityReportTable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent-report" || r.URL.Query().Get("days") != "3" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"days":3,"agents":[{"agent":"bot","changes":2,"held":1,"targets":["app/web"]}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runAgentActivity("levelrail", []string{"--report", "--days", "3", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK || !strings.Contains(out.String(), "bot") || !strings.Contains(out.String(), "app/web") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestAgentActivityReportSubcommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent-report" || r.URL.Query().Get("days") != "3" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(`{"days":3,"agents":[{"agent":"bot"}]}`))
	}))
	defer srv.Close()
	env := func(string) (string, bool) { return "", false }
	var out, errOut bytes.Buffer
	code := runAgentActivity("levelrail", []string{"report", "--days", "3", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, env)
	if code != exitOK || !strings.Contains(out.String(), "bot") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
	for _, args := range [][]string{{"nope"}, {"--days", "3", "report"}} {
		errOut.Reset()
		if code := runAgentActivity("levelrail", args, &out, &errOut, env); code != exitUsage || errOut.Len() == 0 {
			t.Fatalf("args %v: code %d, err %q", args, code, errOut.String())
		}
	}
}
