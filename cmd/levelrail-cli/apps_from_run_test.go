package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsFromRun(t *testing.T) {
	const safePlan = `{"source":"docker_run","suggested_name":"web","deploy":"app","services":[{"name":"web","image":"nginx:1","port":80,"env":[{"key":"TOKEN","secret":true}]}],"warnings":[],"missing_required_env":[]}`
	cases := []struct {
		name        string
		plan        string
		args        []string
		wantCreate  bool
		wantErr     string
		wantOut     string
		wantSecrets bool
	}{
		{name: "preview creates nothing", plan: safePlan, args: []string{"docker run -p 80:80 nginx:1"}, wantOut: "preview only"},
		{name: "create sends the app", plan: safePlan, args: []string{"--create", "--yes", "--env", "TOKEN=s3", "docker run nginx:1"}, wantCreate: true, wantSecrets: true, wantOut: "created app web"},
		{name: "blocking warning refuses", plan: strings.Replace(safePlan, `"warnings":[]`, `"warnings":[{"code":"unsupported_flag","message":"--link: legacy container links are not supported"}]`, 1), args: []string{"--create", "--yes", "docker run nginx:1"}, wantErr: "blocking warnings"},
		{name: "privileged is always refused", plan: strings.Replace(safePlan, `"warnings":[]`, `"warnings":[{"code":"unsupported_flag","message":"--privileged: privileged containers are not supported"}]`, 1), args: []string{"--create", "--yes", "--allow-warnings", "docker run --privileged nginx:1"}, wantErr: "host level access"},
		{name: "host mount is always refused", plan: strings.Replace(safePlan, `"port":80`, `"port":80,"volumes":[{"host_path":"/etc","container_path":"/x","needs_approval":true}]`, 1), args: []string{"--create", "--yes", "--allow-warnings", "docker run -v /etc:/x nginx:1"}, wantErr: "host level access"},
		{name: "docker socket is always refused", plan: strings.Replace(safePlan, `"warnings":[]`, `"warnings":[{"code":"docker_socket","message":"mounts the socket"}]`, 1), args: []string{"--create", "--yes", "--allow-warnings", "docker run nginx:1"}, wantErr: "host level access"},
		{name: "missing env refuses", plan: strings.Replace(safePlan, `"missing_required_env":[]`, `"missing_required_env":["DB"]`, 1), args: []string{"--create", "--yes", "docker run nginx:1"}, wantErr: "missing required env"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var created map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/imports/plan":
					_, _ = w.Write([]byte(tc.plan))
				case "/api/v1/apps":
					_ = json.NewDecoder(r.Body).Decode(&created)
					_, _ = w.Write([]byte(`{"name":"web","image":"nginx:1","port":80}`))
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			args := append([]string{"apps", "from-run", "--api-url", srv.URL}, tc.args...)
			if tc.wantErr != "" {
				stderr := runCLIExpectValidationError(t, args)
				if !strings.Contains(stderr, tc.wantErr) {
					t.Fatalf("stderr = %q", stderr)
				}
			} else {
				stdout, _ := runCLIExpectOK(t, args)
				if !strings.Contains(stdout, tc.wantOut) {
					t.Fatalf("stdout = %q", stdout)
				}
			}
			if (created != nil) != tc.wantCreate {
				t.Fatalf("created = %v, want create %v", created, tc.wantCreate)
			}
			if tc.wantSecrets {
				secrets, _ := created["secrets"].(map[string]any)
				if secrets["TOKEN"] != "s3" {
					t.Fatalf("secrets = %v", created["secrets"])
				}
			}
		})
	}
}
