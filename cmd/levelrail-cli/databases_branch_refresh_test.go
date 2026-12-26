package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBranchRefreshCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"brr_1","status":"running"}`))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPut:
			_, _ = w.Write([]byte(`{"available":true,"masked":true,"schedule":{"cron":"0 3 * * 1","timezone":"UTC","enabled":false,"paused_reason":"the parent has new columns","new_columns":["public.users.phone"]},"runs":[]}`))
		default:
			_, _ = w.Write([]byte(`{"available":false,"reason":"the branch is protected","masked":true,"schedule":{"cron":"0 3 * * 1","timezone":"UTC","enabled":true},"runs":[{"id":"brr_0","started_by":"schedule","status":"failed","reason":"kept its old data"}]}`))
		}
	}))
	defer srv.Close()
	base := "/api/v1/databases/shop/branches/staging/refresh"
	for _, tc := range []struct {
		name string
		args []string
		ok   bool
		call string
		out  string
	}{
		{"schedule without the name is refused locally", []string{"set", "shop", "staging", "--cron", "0 3 * * 1"}, false, "", "--confirm staging"},
		{"schedule", []string{"set", "shop", "staging", "--cron", "0 3 * * 1", "--confirm", "staging"}, true, "GET " + base + ",PUT " + base, "0 3 * * 1"},
		{"run without the name is refused locally", []string{"run", "shop", "staging", "--confirm", "shop"}, false, "", "--confirm staging"},
		{"run", []string{"run", "shop", "staging", "--confirm", "staging"}, true, "POST " + base + "/run", "brr_1"},
		{"show the reason", []string{"show", "shop", "staging"}, true, "GET " + base, "the branch is protected"},
		{"show the failure", []string{"show", "shop", "staging"}, true, "GET " + base, "kept its old data"},
		{"pause", []string{"pause", "shop", "staging"}, true, "PUT " + base, "paused: the parent has new columns\n  new column: public.users.phone"},
		{"remove", []string{"remove", "shop", "staging"}, true, "DELETE " + base, "keeps its data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls = nil
			var out, errOut bytes.Buffer
			code := run("levelrail-cli", append(append([]string{"databases", "branch", "refresh"}, tc.args...), "--api-url", srv.URL), &out, &errOut, func(string) (string, bool) { return "", false })
			if (code == exitOK) != tc.ok || strings.Join(calls, ",") != tc.call || !strings.Contains(out.String()+errOut.String(), tc.out) {
				t.Fatalf("code = %d, calls = %v, output = %s%s", code, calls, out.String(), errOut.String())
			}
		})
	}
}
