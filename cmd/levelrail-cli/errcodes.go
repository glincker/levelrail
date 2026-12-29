package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// Machine-readable error categories in --json error output.
const (
	errCodeValidation  = "validation"
	errCodeNetwork     = "network"
	errCodeAuth        = "unauthorized"
	errCodeForbidden   = "forbidden"
	errCodeNotFound    = "not_found"
	errCodeConflict    = "conflict"
	errCodeRateLimited = "rate_limited"
	errCodeInvalid     = "invalid_request"
	errCodeServer      = "server_error"
	errCodeAPI         = "api_error"
	errCodePartial     = "partial_failure"
)

// jsonError is --json mode's error shape. Error is the original field;
// the rest are additive so scripts can branch without parsing the message.
type jsonError struct {
	Error      string `json:"error"`
	Code       string `json:"code"`
	ExitCode   int    `json:"exit_code"`
	HTTPStatus int    `json:"http_status,omitempty"`
	RetryAfter string `json:"retry_after,omitempty"`
	Hint       string `json:"hint,omitempty"`
	// APICode is the server's own code; Code stays the CLI category scripts already use.
	APICode   string `json:"api_code,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	Fix       string `json:"fix,omitempty"`
	// Why and Next mirror the error, why and next lines of the terminal format.
	Why  string   `json:"why,omitempty"`
	Next []string `json:"next,omitempty"`
	// FixCommand is Fix as argv so an agent can run the remedy without parsing prose.
	FixCommand []string `json:"fix_command,omitempty"`
	// Result is the per item outcome of a partly done bulk action, for scripts that resume it.
	Result any `json:"result,omitempty"`
}

// pendingSignInFix is set when a client is built with no saved login; a 401 then carries it as fix_command.
var pendingSignInFix []string

func errorCodeFor(status int) (code, hint string) {
	switch {
	case status == http.StatusUnauthorized:
		return errCodeAuth, "the token is missing, expired or revoked: run auth login or pass --token"
	case status == http.StatusForbidden:
		return errCodeForbidden, "the token lacks the required ability: see tokens create --abilities"
	case status == http.StatusNotFound:
		return errCodeNotFound, "check the resource name with the matching list command"
	case status == http.StatusConflict, status == http.StatusPreconditionFailed, status == http.StatusPreconditionRequired:
		return errCodeConflict, "the resource is in a state that blocks this change: read the message, fix it, retry"
	case status == http.StatusTooManyRequests:
		return errCodeRateLimited, "wait for retry_after, then retry"
	case status >= 500:
		return errCodeServer, "the control plane failed: check its logs and doctor output"
	case status >= 400:
		return errCodeInvalid, "fix the flagged input and retry, see the verb's --help"
	default:
		return errCodeAPI, ""
	}
}

func newJSONError(err error) jsonError {
	out := jsonError{Error: err.Error(), ExitCode: exitCodeForError(err)}
	var apiErr *apiError
	var valErr *validationError
	var partial *cascadePartialError
	switch {
	case errors.As(err, &partial):
		out.Code, out.Result = errCodePartial, partial.Result
		out.Hint = "some members were not removed: run the same command again to resume"
	case errors.As(err, &apiErr):
		out.HTTPStatus = apiErr.StatusCode
		out.APICode, out.RequestID, out.Fix = apiErr.Code, apiErr.RequestID, apiErr.Fix
		out.Code, out.Hint = errorCodeFor(apiErr.StatusCode)
		if apiErr.Firewall != nil {
			out.Hint = "the instance's ingress firewall blocked the request, not the token: see firewall ingress bots show"
		}
		// A command with a placeholder is not runnable argv, so it stays out.
		if apiErr.FixCommand != "" && !strings.Contains(apiErr.FixCommand, "<") {
			out.FixCommand = strings.Fields(invokedName(apiErr.FixCommand))
		}
		if apiErr.StatusCode == http.StatusUnauthorized {
			out.FixCommand = pendingSignInFix
		}
		_, inline := splitInlineNext(err.Error())
		if why, next, ok := statusGuidance(cliProg, apiErr, inline); ok {
			out.Why, out.Next = why, next
		}
		if apiErr.RetryAfter > 0 {
			out.RetryAfter = apiErr.RetryAfter.Round(time.Second).String()
		}
	case errors.As(err, &valErr):
		out.Code = errCodeValidation
	default:
		out.Code = errCodeNetwork
		out.Hint = "could not reach the control plane: check --api-url and that it is running"
	}
	var ce *cliError
	if apiErr == nil && errors.As(err, &ce) {
		out.Why, out.Next = ce.Why, ce.Next
	}
	if apiErr == nil && out.Why == "" && len(out.Next) == 0 {
		if _, why, next, ok := transportGuidance(cliProg, err); ok {
			out.Why, out.Next = why, next
		}
	}
	if why, next, ok := pinGuidance(cliProg, err); ok {
		out.Why, out.Next = why, next
	}
	if _, inline := splitInlineNext(err.Error()); inline != "" && len(out.Next) == 0 {
		out.Next = []string{inline}
	}
	return out
}

// writeJSONError writes --json mode's error object to out. The original
// "error" field is unchanged.
func writeJSONError(out io.Writer, err error) error {
	return writeJSONValue(out, newJSONError(err))
}
