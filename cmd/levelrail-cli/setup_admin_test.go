package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRunSetupAdmin(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   int
	}{
		{"created", http.StatusOK, exitOK},
		{"admin already exists", http.StatusConflict, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"needs_setup":true}`))
					return
				}
				_ = json.NewDecoder(r.Body).Decode(&got)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"an account already exists"}`))
			}))
			defer srv.Close()
			env := map[string]string{envSetupToken: "tok", envAdminPassword: "long-enough-pw"}
			var out, errb bytes.Buffer
			code := runSetupAdmin("cli", []string{"--api-url", srv.URL, "--username", "root"}, &out, &errb, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if got["setup_token"] != "tok" || got["username"] != "root" {
				t.Errorf("body = %v", got)
			}
			if (tc.want == exitOK) != (code == exitOK) {
				t.Errorf("exit = %d, want ok=%v; stderr=%s", code, tc.want == exitOK, errb.String())
			}
			if bytes.Contains(errb.Bytes(), []byte("long-enough-pw")) || bytes.Contains(out.Bytes(), []byte("long-enough-pw")) {
				t.Error("password leaked to output")
			}
		})
	}
}

func TestRunSetupAdminProbe(t *testing.T) {
	cases := []struct {
		name        string
		probeStatus int
		probeBody   string
		args        []string
		register    int
		down        bool
		wantPost    bool
		wantOK      bool
		wantErr     string
	}{
		{name: "admin exists", probeStatus: http.StatusOK, probeBody: `{"needs_setup":false}`, wantErr: "recover-admin"},
		{name: "unreachable", down: true, wantErr: "could not reach"},
		{name: "older server", probeStatus: http.StatusNotFound, wantErr: "--skip-setup-check"},
		{name: "older server allowed by flag", probeStatus: http.StatusNotFound, args: []string{"--skip-setup-check"}, register: http.StatusOK, wantPost: true, wantOK: true},
		{name: "server error", probeStatus: http.StatusBadGateway, args: []string{"--skip-setup-check"}, wantErr: "502"},
		{name: "html answer", probeStatus: http.StatusOK, probeBody: "<html>", args: []string{"--skip-setup-check"}, wantErr: "needs an admin"},
		{name: "answer without the field", probeStatus: http.StatusOK, probeBody: `{}`, wantErr: "did not say"},
		{name: "token refused", probeStatus: http.StatusOK, probeBody: `{"needs_setup":true}`, register: http.StatusForbidden, wantPost: true, wantErr: "for a fresh one"},
	}
	oldStdin := stdinSource
	stdinSource = strings.NewReader("")
	defer func() { stdinSource = oldStdin }()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			posted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					w.WriteHeader(tc.probeStatus)
					_, _ = w.Write([]byte(tc.probeBody))
					return
				}
				posted = true
				w.WriteHeader(tc.register)
				_, _ = w.Write([]byte(`{"error":"a valid setup token is required"}`))
			}))
			defer srv.Close()
			if tc.down {
				srv.Close()
			}
			env := map[string]string{envSetupToken: "secret-setup-tok", envAdminPassword: "long-enough-pw"}
			var out, errb bytes.Buffer
			code := runSetupAdmin("cli", append([]string{"--api-url", srv.URL}, tc.args...), &out, &errb, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			if posted != tc.wantPost {
				t.Errorf("posted = %v, want %v", posted, tc.wantPost)
			}
			if (code == exitOK) != tc.wantOK {
				t.Errorf("exit = %d, want ok=%v; stderr=%s", code, tc.wantOK, errb.String())
			}
			if !strings.Contains(errb.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want %q", errb.String(), tc.wantErr)
			}
			all := out.String() + errb.String()
			if strings.Contains(all, "secret-setup-tok") || strings.Contains(all, "long-enough-pw") {
				t.Error("secret leaked to output")
			}
		})
	}
}

func TestRunSetupAdminRefusesCleartextHTTP(t *testing.T) {
	defer apiclient.SetInsecureHTTP(false)
	const refusal = "refusing to send credentials over plain http"
	env := map[string]string{envSetupToken: "tok", envAdminPassword: "long-enough-pw", envSetupProbeTimeout: "1ms"}
	for _, insecure := range []bool{false, true} {
		apiclient.SetInsecureHTTP(insecure)
		var out, errb bytes.Buffer
		code := runSetupAdmin("cli", []string{"--api-url", "http://203.0.113.9:1"}, &out, &errb, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
		if code == exitOK || strings.Contains(errb.String(), refusal) == insecure {
			t.Errorf("insecure=%v: exit = %d, stderr = %q", insecure, code, errb.String())
		}
	}
}
