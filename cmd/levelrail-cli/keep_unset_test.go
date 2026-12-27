package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each command sends a full replacement, so stored values must survive unpassed flags.
func TestRun_SetKeepsUnpassedFields(t *testing.T) {
	keyless := filepath.Join(t.TempDir(), "app.conf")
	if err := os.WriteFile(keyless, []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		args   []string
		stored string
		want   []string
	}{
		{"database backup schedule", []string{"backups", "schedule", "set", "main", "--target", "t1", "--cron", "0 3 * * *"},
			`{"backup_retain":9,"backup_retain_days":30}`, []string{`"retain":9`, `"retain_days":30`}},
		{"volume backup schedule", []string{"app-volume-backups", "schedule", "set", "web", "data", "--target", "t1", "--cron", "0 3 * * *"},
			`{"retain":9,"retain_days":30,"sqlite_path":"a.db"}`, []string{`"retain":9`, `"retain_days":30`, `"sqlite_path":"a.db"`}},
		{"compose backup schedule", []string{"apps", "backups", "schedule", "set", "shop", "db", "--target", "t1", "--cron", "0 3 * * *"},
			`[{"service":"db","scheduled":true,"retain":9,"retain_days":30,"enabled":false}]`, []string{`"retain":9`, `"retain_days":30`, `"enabled":false`}},
		{"github actions", []string{"apps", "github-actions", "set", "web", "--no-checks"},
			`{"environment":"staging","report_deployments":false,"report_checks":true}`, []string{`"environment":"staging"`, `"report_deployments":false`, `"report_checks":false`}},
		{"waf", []string{"domains", "waf", "set", "web", "a.example.com", "--rps", "5"},
			`{"waf_enabled":true,"waf_mode":"block","rate_limit_burst":7}`, []string{`"waf_enabled":true`, `"waf_mode":"block"`, `"rate_limit_rps":5`, `"rate_limit_burst":7`}},
		{"update settings", []string{"settings", "updates", "set", "--auto-update"},
			`{"channel":"beta"}`, []string{`"channel":"beta"`, `"auto_update_enabled":true`}},
		{"app file", []string{"apps", "files", "set", "web", "--path", "/etc/app.conf", "--from-file", keyless},
			`{"files":[{"path":"/etc/app.conf","mode":"0600","secret":true}]}`, []string{`"mode":"0600"`, `"secret":true`}},
		{"compose source", []string{"apps", "git-source", "compose", "web", "--repo", "https://example.com/r.git"},
			`{"branch":"prod","compose_path":"d/c.yml","trigger_mode":"release"}`, []string{`"branch":"prod"`, `d/c.yml`, `"trigger_mode":"release"`}},
		{"app schedule", []string{"apps", "schedule", "set", "web", "--cron", "0 3 * * *", "--branch", "main"},
			`{"service_name":"web","timezone":"Europe/Paris","enabled":false}`, []string{`"timezone":"Europe/Paris"`, `"enabled":false`}},
		{"network share", []string{"network-shares", "update", "s1", "--name", "n", "--protocol", "nfs", "--host", "h", "--remote-path", "/x"},
			`{"mount_options":"ro","username":"u"}`, []string{`"mount_options":"ro"`, `"username":"u"`}},
		{"backup target", []string{"backup-targets", "update", "t1", "--name", "n", "--provider", "r2", "--bucket", "b"},
			`{"provider":"r2","endpoint":"https://e.example.com","region":"auto"}`, []string{`"endpoint":"https://e.example.com"`, `"region":"auto"`}},
		{"redirect", []string{"domains", "redirect", "set", "web", "a.example.com", "--target", "https://b.example.com"},
			`{"enabled":true,"status_code":302}`, []string{`"status_code":302`}},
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
			for _, want := range tc.want {
				if !strings.Contains(sent, want) {
					t.Errorf("body = %s, want %s", sent, want)
				}
			}
		})
	}
}
