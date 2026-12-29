package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionLogin_TwoFactorPromptsAndVerifies(t *testing.T) {
	old, oldCI := approvalInteractive, ciMode
	approvalInteractive, ciMode = func() bool { return true }, false
	t.Cleanup(func() { approvalInteractive, ciMode = old, oldCI })
	t.Setenv("HOME", t.TempDir())

	for _, tc := range []struct{ name, input, want string }{
		{"authenticator code", "123456\n", `"code":"123456"`},
		{"recovery code", "abcd-efgh\n", `"recovery_code":"abcd-efgh"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/auth/2fa/verify" {
					b, _ := io.ReadAll(r.Body)
					body = string(b)
				}
				_, _ = w.Write([]byte(`{"mfa_required":true,"mfa_token":"pending"}`))
			}))
			defer srv.Close()
			var stderr bytes.Buffer
			sf := sessionFlags{username: "admin", password: "correct-horse", apiURLFlag: srv.URL}
			if _, _, err := loggedInSessionClient(context.Background(), sf, "lr-2fa", envMap(), strings.NewReader(tc.input), &stderr); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(body, tc.want) || !strings.Contains(body, `"mfa_token":"pending"`) {
				t.Errorf("verify body = %s", body)
			}
		})
	}
}

// A temporary password signs in, but every command must send the person to the dashboard.
func TestSessionLogin_TemporaryPasswordPointsToTheDashboard(t *testing.T) {
	old, oldCI := approvalInteractive, ciMode
	approvalInteractive, ciMode = func() bool { return true }, false
	t.Cleanup(func() { approvalInteractive, ciMode = old, oldCI })
	t.Setenv("HOME", t.TempDir())

	for name, login := range map[string]string{ //nolint:gosec // stub server answers, not credentials
		"password only":   `{"username":"admin","password_change_required":true}`,
		"with two-factor": `{"mfa_required":true,"mfa_token":"pending"}`,
	} {
		t.Run(name, func(t *testing.T) {
			loggedOut := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/login":
					_, _ = io.WriteString(w, login)
				case "/api/v1/auth/2fa/verify":
					_, _ = io.WriteString(w, `{"username":"admin","password_change_required":true}`)
				case "/api/v1/auth/logout":
					loggedOut = true
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer srv.Close()
			sf := sessionFlags{username: "admin", password: "temporary-1", apiURLFlag: srv.URL}
			_, _, err := loggedInSessionClient(context.Background(), sf, "lr-due", envMap(), strings.NewReader("123456\n"), io.Discard)
			if err == nil || !strings.Contains(err.Error(), srv.URL+"/login") || !strings.Contains(err.Error(), "new password") {
				t.Fatalf("err = %v", err)
			}
			if !loggedOut {
				t.Error("the unusable session was kept")
			}
		})
	}
}

func TestTwoFactorRequiredError_NamesCIFlows(t *testing.T) {
	old := ciMode
	t.Cleanup(func() { ciMode = old })

	ciMode = true
	msg := twoFactorRequiredError("lr", "signed in").Error()
	for _, want := range []string{"apps ci token", "docs/use-any-ci.md", envLevelrailToken, "--expires-in-days"} {
		if !strings.Contains(msg, want) {
			t.Errorf("CI message lacks %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, "--device") {
		t.Errorf("CI message offers an interactive flow: %s", msg)
	}

	ciMode = false
	if msg := twoFactorRequiredError("lr", "signed in").Error(); !strings.Contains(msg, "--device") {
		t.Errorf("terminal message lacks --device: %s", msg)
	}
}
