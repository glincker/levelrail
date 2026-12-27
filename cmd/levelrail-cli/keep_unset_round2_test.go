package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Each command sends a full replacement, so stored values must survive unpassed flags.
func TestRun_SetKeepsUnpassedFieldsRound2(t *testing.T) {
	t.Setenv("LR_TEST_MAIL_SECRET", "s")
	cases := []struct {
		name   string
		args   []string
		stored string
		want   []string
	}{
		{"auth gate", []string{"domains", "auth-gate", "set", "web", "a.example.com", "--timeout", "5"},
			`{"configured":true,"provider":"external","auth_url":"http://auth","check_path":"/c"}`, []string{`"auth_url":"http://auth"`, `"check_path":"/c"`, `"timeout_seconds":5`}},
		{"vault", []string{"vault", "set", "--namespace", "n"},
			`{"enabled":true,"address":"https://v","auth_method":"approle","role_id":"r"}`, []string{`"address":"https://v"`, `"auth_method":"approle"`, `"role_id":"r"`}},
		{"mail storage", []string{"mail", "storage", "set", "--bucket", "b2", "--secret-env", "LR_TEST_MAIL_SECRET"},
			`{"kind":"s3","bucket":{"region":"r","bucket":"b","path_style":true}}`, []string{`"kind":"s3"`, `"bucket":"b2"`, `"region":"r"`, `"path_style":true`}},
		{"session policy", []string{"session-policy", "set", "t1", "--max-age", "12h"},
			`[{"team_id":"t1","idle_timeout":"30m0s","require_mfa":true}]`, []string{`"idle_timeout":"30m0s"`, `"require_mfa":true`}},
		{"restore schedule", []string{"projects", "restore-schedule", "set", "p1", "--keep", "3"},
			`{"cron":"0 3 * * *","keep":7,"enabled":false}`, []string{`"cron":"0 3 * * *"`, `"keep":3`, `"enabled":false`}},
		{"broker", []string{"apps", "broker", "set", "web", "--route", "r", "--prefix", "Bearer "},
			`{"routes":[{"name":"r","upstream":"https://u","header":"X-K","stored_key":"K"}]}`, []string{`"upstream":"https://u"`, `"header":"X-K"`, `"stored_key":"K"`}},
		{"nas", []string{"nas", "set", "h1", "--port", "162"},
			`{"hosts":[{"host":"h1","username":"u","auth_protocol":"sha512","volume_warn_percent":80}]}`, []string{`"username":"u"`, `"auth_protocol":"sha512"`, `"volume_warn_percent":80`}},
		{"log archive", []string{"logs", "archive", "set", "--target", "t1", "--retention-days", "3"},
			`[{"interval":"6h0m0s","enabled":false}]`, []string{`"interval":"6h0m0s"`, `"enabled":false`}},
		{"build cache", []string{"apps", "build-cache", "set", "web", "--target", "t1"},
			`[{"app_name":"web","mode":"min","enabled":false}]`, []string{`"mode":"min"`, `"enabled":false`}},
		{"database resources", []string{"databases", "set-resources", "main", "--cpu", "1"},
			`{"resources":{"memory_bytes":5}}`, []string{`"memory_bytes":5`, `"nano_cpus":1000000000`}},
		{"iam policy", []string{"iam", "policies", "update", "p1", "--name", "n", "--document", testPolicyDocumentJSON},
			`{"description":"keep me"}`, []string{`"description":"keep me"`}},
		{"cloud connection", []string{"cloud", "connection", "update", "c1", "--region", "r2"},
			`{"connections":[{"name":"c1","config":{"role_arn":"arn:x"}}]}`, []string{`"region":"r2"`, `"role_arn":"arn:x"`}},
		{"secret connection", []string{"secrets", "connection", "update", "s1", "--namespace", "n", "--credential-ref", "a/b"},
			`{"connections":[{"name":"s1","config":{"address":"https://v"}}]}`, []string{`"address":"https://v"`, `"namespace":"n"`}},
		{"node reservation", []string{"nodes", "reserve", "set", "n1", "os", "--cpu-milli", "5"},
			`{"reservations":[{"purpose":"os","memory_bytes":1048576}]}`, []string{`"memory_bytes":1048576`}},
		{"failure policy", []string{"nodes", "failure-policy", "set", "n1", "--grace", "60"},
			`{"policy":{"mode":"auto"}}`, []string{`"mode":"auto"`, `"grace_seconds":60`}},
		{"node wake", []string{"nodes", "wake", "n1", "--set-mac", "aa:bb:cc:dd:ee:ff"},
			`{"broadcast":"10.0.0.255"}`, []string{`"broadcast":"10.0.0.255"`}},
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
