package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestNewJSONError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		code     string
		exit     int
		status   int
		hint     bool
		retryFor string
	}{
		{"not found", fmt.Errorf("get app: %w", &apiError{StatusCode: 404, Message: "no such app"}), errCodeNotFound, exitAPIError, 404, true, ""},
		{"unauthorized", &apiError{StatusCode: 401, Message: "bad token"}, errCodeAuth, exitAPIError, 401, true, ""},
		{"forbidden", &apiError{StatusCode: 403, Message: "lacks deploy"}, errCodeForbidden, exitAPIError, 403, true, ""},
		{"conflict", &apiError{StatusCode: 409, Message: "protected"}, errCodeConflict, exitAPIError, 409, true, ""},
		{"precondition", &apiError{StatusCode: 412, Message: "stale"}, errCodeConflict, exitAPIError, 412, true, ""},
		{"rate limited", &apiError{StatusCode: 429, Message: "slow down", RetryAfter: 30 * time.Second}, errCodeRateLimited, exitAPIError, 429, true, "30s"},
		{"bad request", &apiError{StatusCode: 400, Message: "bad"}, errCodeInvalid, exitAPIError, 400, true, ""},
		{"server", &apiError{StatusCode: 502, Message: "boom"}, errCodeServer, exitAPIError, 502, true, ""},
		{"validation", newValidationError("--name is required"), errCodeValidation, exitValidation, 0, false, ""},
		{"network", errors.New("dial tcp: refused"), errCodeNetwork, exitNetwork, 0, true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := newJSONError(tc.err)
			if got.Code != tc.code || got.ExitCode != tc.exit || got.HTTPStatus != tc.status || got.RetryAfter != tc.retryFor || (got.Hint != "") != tc.hint {
				t.Errorf("newJSONError = %+v", got)
			}
			if got.Error != tc.err.Error() {
				t.Errorf("error message changed: %q", got.Error)
			}
		})
	}
}

func TestWriteJSONErrorKeepsErrorField(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSONError(&buf, &apiError{StatusCode: 404, Message: "gone"}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["error"] == "" || got["code"] != errCodeNotFound || got["exit_code"] != float64(exitAPIError) || got["http_status"] != float64(404) {
		t.Errorf("got %v", got)
	}
}

func TestJSONErrorFixCommandOnUnauthorized(t *testing.T) {
	pendingSignInFix = signInFixArgv("levelrail", "default", "http://127.0.0.1:8080")
	t.Cleanup(func() { pendingSignInFix = nil })
	got := newJSONError(&apiError{StatusCode: 401, Message: "not signed in"})
	want := []string{"levelrail", "login", "http://127.0.0.1:8080", "--profile", "default"}
	if fmt.Sprint(got.FixCommand) != fmt.Sprint(want) {
		t.Errorf("fix_command = %v, want %v", got.FixCommand, want)
	}
	if other := newJSONError(&apiError{StatusCode: 404, Message: "gone"}); other.FixCommand != nil {
		t.Errorf("404 must not carry fix_command: %v", other.FixCommand)
	}
}

func TestJSONErrorWhyAndNext(t *testing.T) {
	old := cliProg
	cliProg = "lr"
	t.Cleanup(func() { cliProg = old })
	refused := &url.Error{Op: "Get", URL: "http://127.0.0.1:1/api/v1/apps", Err: syscall.ECONNREFUSED}
	tests := []struct {
		name string
		err  error
		why  string
		next []string
	}{
		{"cli error", withGuidance(newValidationError("no app here"), "no app.yaml in this directory", "lr init"), "no app.yaml in this directory", []string{"lr init"}},
		{"inline next", newValidationError("app is locked. next: lr apps unlock web"), "", []string{"lr apps unlock web"}},
		{"transport", refused, "connection refused, nothing is listening at that address", []string{"lr doctor"}},
		{"forbidden", &apiError{StatusCode: 403, Message: "lacks deploy"}, "the token is valid but lacks the ability this call needs", []string{"lr whoami"}},
		{"wrong password or code", &apiError{StatusCode: 403, Code: "step_up_invalid", Message: "the password or code is not correct"}, "", nil},
		{"plain", newValidationError("--name is required"), "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := newJSONError(tc.err)
			if got.Why != tc.why || !slices.Equal(got.Next, tc.next) {
				t.Errorf("why=%q next=%q, want why=%q next=%q", got.Why, got.Next, tc.why, tc.next)
			}
			var buf bytes.Buffer
			if err := writeJSONError(&buf, tc.err); err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			if _, has := raw["next"]; has != (len(tc.next) > 0) {
				t.Errorf("next key present=%v in %s", has, buf.String())
			}
		})
	}
}
