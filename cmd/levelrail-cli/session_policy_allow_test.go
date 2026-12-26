package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_SessionPolicyAllowClears(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"empty value clears", []string{"--allow", ""}, `"ip_allowlist":[]`},
		{"omitted flag keeps", []string{"--max-age", "12h"}, `"ip_allowlist":["10.0.0.0/8"]`},
		{"empty entries dropped", []string{"--allow", "", "--allow", "192.0.2.1"}, `"ip_allowlist":["192.0.2.1"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`[{"team_id":"t1","ip_allowlist":["10.0.0.0/8"]}]`))
					return
				}
				b, _ := io.ReadAll(r.Body)
				sent = string(b)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			runCLIExpectOK(t, append(append([]string{"session-policy", "set", "t1"}, tc.args...), "--api-url", srv.URL))
			if !strings.Contains(sent, tc.want) {
				t.Errorf("body = %s, want %s", sent, tc.want)
			}
		})
	}
}
