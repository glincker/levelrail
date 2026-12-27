package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_BackupScheduleSetTimezone(t *testing.T) {
	cases := []struct {
		name string
		cmd  []string
	}{
		{"volume", []string{"app-volume-backups", "schedule", "set", "web", "data"}},
		{"compose", []string{"apps", "backups", "schedule", "set", "web", "db"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					if strings.HasSuffix(r.URL.Path, "compose-db-services") {
						_, _ = w.Write([]byte(`[]`))
						return
					}
					_, _ = w.Write([]byte(`{}`))
					return
				}
				body = map[string]any{}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
				}
				_, _ = w.Write([]byte(`{"timezone":"Europe/Berlin"}`))
			}))
			defer srv.Close()

			args := append(append([]string{}, tc.cmd...), "--target", "tgt_1", "--cron", "0 3 * * *", "--api-url", srv.URL)
			stdout, _ := runCLIExpectOK(t, append(args, "--timezone", "Europe/Berlin"))
			if body["timezone"] != "Europe/Berlin" || !strings.Contains(stdout, "Europe/Berlin") {
				t.Errorf("body = %v, stdout = %q, want the zone sent and shown", body, stdout)
			}
			runCLIExpectOK(t, args)
			if _, ok := body["timezone"]; ok {
				t.Errorf("body = %v, want no timezone when the flag is omitted", body)
			}
		})
	}
}
