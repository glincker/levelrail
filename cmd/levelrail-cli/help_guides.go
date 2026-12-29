package main

import (
	"fmt"
	"strings"
)

// helpGuide is a short offline page for scripts and agents. A name must never be a command.
type helpGuide struct {
	name, title string
	body        func(prog string) string
}

var helpGuides = []helpGuide{
	{"scripting", "JSON output, errors and unattended runs, for scripts and agents", scriptingGuide},
	{"exit-codes", "What each exit code means", exitCodesGuide},
	{"environment", "Environment variables the CLI reads", environmentGuide},
}

func scriptingGuide(prog string) string {
	// ref: d18e7a057864
	return fmt.Sprintf(`Commands that return data take --json (same as --output json) and --query
with a JMESPath expression. With --json, stdout carries only the JSON result.

A failure also prints an error object to stdout; the message still goes to stderr:
  {"error": "...", "code": "not_found", "exit_code": 4, "http_status": 404,
   "why": "the cause", "next": ["a command to run"]}
"code" is one of validation, network, unauthorized, forbidden, not_found,
conflict, rate_limited, invalid_request, server_error, api_error.
"why", "next", "hint", "http_status" and "retry_after" appear when they apply.

--non-interactive (alias --no-input) never prompts: a command that needs input
exits non-zero and names the flag or variable to set. The same happens with
CI=true or when stdin or stdout is not a terminal.

  %[1]s commands --json     every command with summary and usage
  %[1]s help exit-codes     what the exit status means
  %[1]s help environment    variables, including the token and server URL
`, prog)
}

func exitCodesGuide(string) string {
	rows := []struct {
		code int
		text string
	}{
		{exitOK, "success"},
		{exitUsage, "usage error (unknown command, missing argument, bad flag), or a check that failed"},
		{exitValidation, "validation error: the request is invalid; also pending changes for diff"},
		{exitNetwork, "the server could not be reached"},
		{exitAPIError, "the server replied with an error; see code and http_status with --json"},
		{exitDeployFailed, "apps wait reached a failed deploy"},
		{exitDeployTimeout, "gave up before the deploy finished"},
		{exitNotLive, "deploy or domain did not end up live"},
		{exitEnvConflict, "env changed since it was read: reload and retry"},
		{exitSchemaDiffers, "databases diff --exit-code found different or unreadable schemas"},
		{exitUpdateAvail, "update --check --exit-code found a newer release"},
	}
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "  %2d  %s\n", r.code, r.text)
	}
	return b.String()
}

func environmentGuide(string) string {
	return `Sign in. A flag wins, then these, then the APP_ form, then the saved profile:
  LEVELRAIL_TOKEN, APP_API_TOKEN        API token
  LEVELRAIL_API_URL, APP_API_URL        server URL
  LEVELRAIL_PROFILE, APP_PROFILE        saved profile name

Unattended runs (on for 1, true or yes):
  CI, LEVELRAIL_CI                      no prompts, color, pager or update hint
  LEVELRAIL_NON_INTERACTIVE             never prompt

Output:
  NO_COLOR, CLICOLOR=0                  color off
  FORCE_COLOR, CLICOLOR_FORCE           color without a terminal
  PAGER                                 pager command, "off" disables it
  APP_CLI_PROGRESS_INTERVAL             quiet time before a progress line (default 15s)

Update checks:
  LEVELRAIL_NO_UPDATE_CHECK             no update hint or version warning
  LEVELRAIL_UPDATE_CHECK_DAYS           days between checks, 0 disables
`
}
