package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_ListFilters(t *testing.T) {
	tests := []struct {
		name string
		args []string
		body string
		want []string
		not  []string
	}{
		{
			"nodes status, sort and local paging", []string{"nodes", "list", "--status", "ready", "--sort", "-name", "--limit", "1"},
			`[{"id":"nd_a","name":"alpha","status":"ready"},{"id":"nd_z","name":"zulu","status":"ready"},{"id":"nd_off","name":"zz","status":"offline"}]`,
			[]string{"nd_z"}, []string{"nd_a", "nd_off"},
		},
		{
			"users status", []string{"users", "list", "--status", "disabled"},
			`[{"id":"user_on","email":"a@example.com"},{"id":"user_off","email":"b@example.com","disabled":true}]`,
			[]string{"user_off"}, []string{"user_on"},
		},
		{
			"channels q and status", []string{"channels", "list", "--q", "ops", "--status", "failing"},
			`[{"id":"chn_ok","name":"ops"},{"id":"chn_bad","name":"ops-bad","failing_streak":2},{"id":"chn_other","name":"dev","failing_streak":2}]`,
			[]string{"chn_bad"}, []string{"chn_ok", "chn_other"},
		},
		{
			"backup targets q and limit", []string{"backup-targets", "list", "--q", "prod", "--sort", "name", "--limit", "1"},
			`[{"id":"bkt_b","name":"prod-b"},{"id":"bkt_a","name":"prod-a"},{"id":"bkt_c","name":"dev"}]`,
			[]string{"bkt_a"}, []string{"bkt_b", "bkt_c"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			for _, format := range []string{"table", "json"} {
				args := append(append([]string{}, tc.args...), "--output", format, "--api-url", srv.URL)
				stdout, _ := runCLIExpectOK(t, args)
				if format == "json" && !json.Valid([]byte(stdout)) {
					t.Errorf("invalid json: %q", stdout)
				}
				for _, s := range tc.want {
					if !strings.Contains(stdout, s) {
						t.Errorf("%s: missing %q in %q", format, s, stdout)
					}
				}
				for _, s := range tc.not {
					if strings.Contains(stdout, s) {
						t.Errorf("%s: unexpected %q in %q", format, s, stdout)
					}
				}
			}
		})
	}
}
