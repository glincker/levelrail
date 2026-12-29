package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDatabasesCreateBackupSchedule(t *testing.T) {
	cases := []struct {
		name, targets, schedule string
		wantCreate              bool
		want                    string
	}{
		{"only target", `[{"id":"t1","name":"s3"}]`, "0 3 * * *", true, `"backup_target_id":"t1"`},
		{"no target", `[]`, "0 3 * * *", false, "backup-targets create"},
		{"two targets", `[{"id":"t1"},{"id":"t2"}]`, "0 3 * * *", false, "--backup-target"},
		{"bad cron", `[{"id":"t1"}]`, "every day", false, "--backup-schedule"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var created string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/backup-targets" {
					_, _ = io.WriteString(w, c.targets)
					return
				}
				if r.Method == http.MethodPost && r.URL.Path == "/api/v1/databases" {
					b, _ := io.ReadAll(r.Body)
					created = string(b)
					w.WriteHeader(http.StatusCreated)
				}
				_, _ = io.WriteString(w, `{"name":"pg","engine":"postgres"}`)
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"databases", "create", "--name", "pg", "--engine", "postgres", "--backup-schedule", c.schedule, "--no-wait", "--api-url", srv.URL}, &stdout, &stderr, envMap())
			if (created != "") != c.wantCreate {
				t.Fatalf("created = %q, code %d, stderr %s", created, code, stderr.String())
			}
			got := stderr.String() + created
			if !strings.Contains(got, c.want) {
				t.Errorf("output %q does not contain %q", got, c.want)
			}
		})
	}
}
