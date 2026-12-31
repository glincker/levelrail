package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_FailureNextCommands(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/functions/fn/invocations":
			_, _ = w.Write([]byte(`{"invocations":[{"id":"bad","status":502,"replayable":true}]}`))
		case "/api/v1/functions/quiet/invocations":
			_, _ = w.Write([]byte(`{"invocations":[{"id":"ok","status":404}]}`))
		default:
			_, _ = w.Write([]byte(`[{"id":"run1","status":"failed"}]`))
		}
	}))
	t.Cleanup(api.Close)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"functions", "invocations", "fn"}, "functions invoke fn --replay bad"},
		{[]string{"functions", "invocations", "quiet"}, ""},
		{[]string{"apps", "scheduled-tasks", "runs", "app", "task"}, "jobs logs app task --run run1"},
	} {
		code, out, stderr := runCLI(append(tc.args, "--token", "t", "--api-url", api.URL)...)
		if code != exitOK {
			t.Fatalf("%v = %d %q", tc.args, code, stderr)
		}
		if tc.want == "" && strings.Contains(out, "--replay") || !strings.Contains(out, tc.want) {
			t.Errorf("%v output = %q, want %q", tc.args, out, tc.want)
		}
	}
}
