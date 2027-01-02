package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentsSessionPrintsReversals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/agents/a1/session-plan" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"grouping":"a guess","sessions":[{"started_at":"s","ended_at":"e","steps":[{"method":"POST","path":"/p","reversal":"exact","command":"apps deploys rollback-to web dep_1"},{"method":"PUT","path":"/env","reversal":"none"}],"order":[{"step":0,"covers":[0]}],"blocked":[{"step":1,"code":"irreversible","reason":"nothing recorded"}]}]}`)
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := runAgentsSession("lr", []string{"a1", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK || !strings.Contains(out.String(), "1. lr apps deploys rollback-to web dep_1") || !strings.Contains(out.String(), "PUT /env: nothing recorded") || !strings.Contains(out.String(), "a guess") {
		t.Fatalf("exit = %d, out = %q, err = %q", code, out.String(), errOut.String())
	}
}
