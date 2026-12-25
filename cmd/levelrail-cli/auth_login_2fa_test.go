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
