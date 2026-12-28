package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// unlinkServer has two-factor on and, like the real one, accepts each code only once.
func unlinkServer(t *testing.T, twoFactor bool) *httptest.Server {
	t.Helper()
	used := map[string]bool{}
	take := func(r *http.Request) bool {
		var body struct {
			Code     string `json:"code"`
			Recovery string `json:"recovery_code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got := body.Code + body.Recovery
		if got == "" || used[got] {
			return false
		}
		used[got] = true
		return true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/auth/login":
			if twoFactor {
				_, _ = io.WriteString(w, `{"mfa_required":true,"mfa_token":"pending"}`)
				return
			}
			_, _ = io.WriteString(w, `{"username":"pat@example.com"}`)
		case "POST /api/v1/auth/2fa/verify":
			if !take(r) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"username":"pat@example.com"}`)
		case "DELETE /api/v1/auth/link/github", "DELETE /api/v1/auth/account":
			if twoFactor && !take(r) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"error":"the password or code is not correct","code":"step_up_invalid"}`)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAuthUnlinkFlagsAfterProviderAndTwoFactor(t *testing.T) {
	oldInteractive, oldCI := approvalInteractive, ciMode
	t.Cleanup(func() { approvalInteractive, ciMode = oldInteractive, oldCI })
	ciMode = false
	t.Setenv("HOME", t.TempDir())

	for _, tc := range []struct {
		name      string
		args      []string
		twoFactor bool
		terminal  bool
		input     string
		wantExit  bool
		wantErr   string
	}{
		{"flags after the provider", []string{"unlink", "github"}, false, false, "", true, ""},
		{"code signs in, next code confirms", []string{"unlink", "github", "--code", "111111"}, true, true, "222222\n", true, "used up"},
		{"both codes typed", []string{"unlink", "github"}, true, true, "111111\n222222\n", true, "used up"},
		{"same code typed again", []string{"unlink", "github", "--code", "111111"}, true, true, "111111\n", false, "not correct"},
		{"no terminal, recovery code confirms", []string{"unlink", "github", "--code", "111111", "--recovery-code", "abcd-efgh"}, true, false, "", true, ""},
		{"no terminal, one code", []string{"unlink", "github", "--code", "111111"}, true, false, "", false, "second one"},
		{"delete account asks for the next code too", []string{"delete-account", "--confirm", "pat@example.com", "--code", "111111"}, true, true, "222222\n", true, "used up"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			approvalInteractive = func() bool { return tc.terminal }
			srv := unlinkServer(t, tc.twoFactor)
			args := append(tc.args[1:len(tc.args):len(tc.args)], "--username", "pat@example.com", "--password", "correct-horse", "--api-url", srv.URL)
			run := runAuthUnlink
			if tc.args[0] == "delete-account" {
				run = runAuthDeleteAccount
			}
			var out, errOut bytes.Buffer
			code := run("lr-unlink", args, &out, &errOut, envMap(), strings.NewReader(tc.input))
			if (code == exitOK) != tc.wantExit {
				t.Fatalf("exit = %d: %s", code, errOut.String())
			}
			if !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr lacks %q: %s", tc.wantErr, errOut.String())
			}
			if strings.Contains(errOut.String(), "lacks the ability") {
				t.Errorf("a refused code is blamed on the token: %s", errOut.String())
			}
		})
	}
}

func TestAuthUnlinkErrorHints(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{http.StatusForbidden, `{"error":"the password or code is not correct","code":"step_up_invalid"}`, "with your password"},
		{http.StatusNotFound, `{"error":"this provider is not linked"}`, "auth linked"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1/auth/login" {
				_, _ = io.WriteString(w, `{"username":"pat@example.com"}`)
				return
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		}))
		var out, errOut bytes.Buffer
		code := runAuth("lr", []string{"unlink", "github", "--username", "pat@example.com", "--password", "p", "--api-url", srv.URL},
			&out, &errOut, func(string) (string, bool) { return "", false })
		srv.Close()
		got := errOut.String()
		if code == exitOK || !strings.Contains(got, tc.want) || strings.Contains(got, "ability") || strings.Contains(got, "--force") || strings.Contains(got, "apps list") {
			t.Errorf("%d: exit = %d, stderr = %q", tc.status, code, got)
		}
	}
}

func TestAuthUnlinkWaitsForApproval(t *testing.T) {
	old, oldPoll := approvalInteractive, approvalPollInterval
	approvalInteractive, approvalPollInterval = func() bool { return false }, time.Millisecond
	t.Cleanup(func() { approvalInteractive, approvalPollInterval = old, oldPoll })
	t.Setenv("HOME", t.TempDir())

	unlinked := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/auth/login":
			_, _ = io.WriteString(w, `{"approval_required":true,"approval_id":"a1","approval_match":42}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/auth/link/github":
			unlinked = true
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, `{"status":"approved","username":"pat@example.com"}`)
		}
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	code := runAuth("lr", []string{"unlink", "github", "--wait", "--username", "pat@example.com", "--password", "p", "--api-url", srv.URL},
		&out, &errOut, func(string) (string, bool) { return "", false })
	if code != exitOK || !unlinked {
		t.Fatalf("exit = %d, unlinked = %v, stderr = %q", code, unlinked, errOut.String())
	}
}
