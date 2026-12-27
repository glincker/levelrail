package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An explicitly passed empty or zero value must not be replaced by the stored one.
func TestRun_SetSendsExplicitEmpty(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		stored string
		want   string
		reject string
	}{
		{"office hours timezone", []string{"apps", "office-hours", "web", "--stop", "0 19 * * *", "--start", "0 7 * * *", "--timezone", ""},
			`{"schedule":{"timezone":"Europe/Paris"}}`, `"schedule"`, "Europe/Paris"},
		{"redirect status", []string{"domains", "redirect", "set", "web", "a.example.com", "--target", "https://b.example.com", "--status", "0"},
			`{"enabled":true,"status_code":302}`, `"status_code":301`, "302"},
		{"cloud connection region", []string{"cloud", "connection", "update", "c1", "--region", ""},
			`{"connections":[{"name":"c1","config":{"region":"eu","account_id":"a1"}}]}`, `"account_id":"a1"`, `"region"`},
		{"secret connection namespace", []string{"secrets", "connection", "update", "c1", "--namespace", ""},
			`{"connections":[{"name":"c1","config":{"namespace":"ns","mount":"kv"}}]}`, `"mount":"kv"`, `"namespace"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(tc.stored))
					return
				}
				b, _ := io.ReadAll(r.Body)
				sent = string(b)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			runCLIExpectOK(t, append(append([]string{}, tc.args...), "--api-url", srv.URL))
			if !strings.Contains(sent, tc.want) || strings.Contains(sent, tc.reject) {
				t.Errorf("body = %s, want %s without %s", sent, tc.want, tc.reject)
			}
		})
	}
}
